# syntax=docker/dockerfile:1

ARG NODE_IMAGE_TAG=20-alpine
ARG GOLANG_IMAGE_TAG=1.26-alpine
ARG ALPINE_IMAGE_TAG=3.20
ARG NGINX_IMAGE_TAG=1.27-alpine
ARG FLUTTER_IMAGE_TAG=3.44.0

# Stage ui build
FROM node:${NODE_IMAGE_TAG} AS ui-build
WORKDIR /app
RUN npm i -g pnpm
COPY cwclock-ui/package.json cwclock-ui/pnpm-lock.yaml cwclock-ui/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY cwclock-ui/ ./
COPY manifest.json ./manifest.json
RUN pnpm run build:docker

# Stage api build
FROM golang:${GOLANG_IMAGE_TAG} AS api-build
WORKDIR /app
COPY cwclock-api/go.mod cwclock-api/go.sum ./
RUN go mod download
COPY cwclock-api/ ./
COPY manifest.json ./manifest.json
RUN CGO_ENABLED=0 go build -o /out/cwclock-api .

# Stage cli-wasm build: the cwclock CLI compiled to WebAssembly for the Web CLI
# terminal of the interface (served at /cli/ by the ui stage). web.sh writes
# cwclock.wasm.gz (the program) and wasm_exec.js (the Go runtime glue); the UI
# ships the static /cli/worker.js that loads them.
FROM golang:${GOLANG_IMAGE_TAG} AS cli-wasm-build
RUN apk add --no-cache gzip
WORKDIR /app
COPY cwclock-cli/go.mod cwclock-cli/go.sum ./
RUN go mod download
COPY cwclock-cli/ ./
COPY VERSION /VERSION
RUN sh ./web.sh /out "$(cat /VERSION)"

# Stage mobile build (android only)
# Rewritten from React Native to Flutter in ai-instruct-118, after repeated
# RN/Kotlin/Gradle toolchain incompatibilities (ai-instruct-115/116/117) -
# the cirruslabs Flutter image bundles its own compatible JDK/Android SDK/
# Gradle, so none of the manual SDK/Gradle install the RN stage needed is
# necessary anymore.
FROM ghcr.io/cirruslabs/flutter:${FLUTTER_IMAGE_TAG} AS mobile-build
WORKDIR /app

COPY cwclock-mobile/ ./
COPY .docker/android ./android/
COPY VERSION ./VERSION

# CWCloud console behind the app's "Create a CWCloud account" links, compiled in
# with --dart-define (blank falls back to https://console.cwcloud.tech in
# lib/common/cwcloud_console.dart).
ARG CWCLOCK_CWCLOUD_CONSOLE_URL=https://console.cwcloud.tech

# Release builds must be signed with a persistent key (see the signingConfigs
# comment in android/app/build.gradle.kts) or self-update breaks with
# "App not installed" every time the signing key rotates between builds
# (ai-instruct-128). The keystore is supplied as a build secret, never baked
# into an image layer; when it's absent (e.g. local/dev builds) the mounted
# file is empty and Gradle falls back to debug signing.
RUN --mount=type=secret,id=mobile_keystore,target=/run/secrets/mobile_keystore.jks \
    --mount=type=secret,id=mobile_keystore_password,env=MOBILE_KEYSTORE_PASSWORD \
    --mount=type=secret,id=mobile_key_alias,env=MOBILE_KEY_ALIAS \
    --mount=type=secret,id=mobile_key_password,env=MOBILE_KEY_PASSWORD \
    VERSION="$(cat VERSION)" && \
    ANDROID_VERSION_CODE="$(echo "${VERSION}" | awk -F. '{printf "%d%02d%02d", $1, $2, $3}')" && \
    sed -i "s/^version: .*/version: ${VERSION}+${ANDROID_VERSION_CODE}/" pubspec.yaml && \
    flutter pub get && \
    if [ -s /run/secrets/mobile_keystore.jks ]; then export MOBILE_KEYSTORE_PATH=/run/secrets/mobile_keystore.jks; fi && \
    flutter build apk --release --dart-define=CWCLOCK_CWCLOUD_CONSOLE_URL="${CWCLOCK_CWCLOUD_CONSOLE_URL}" && \
    mv /app/build/app/outputs/flutter-apk/app-release.apk "/app/build/app/outputs/flutter-apk/cwclock-v${VERSION}.apk"

# Stage api run
FROM alpine:${ALPINE_IMAGE_TAG} AS api
RUN apk add --no-cache ca-certificates
COPY --from=api-build /out/cwclock-api /usr/local/bin/cwclock-api
COPY --from=api-build /app/manifest.json /manifest.json
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/cwclock-api"]

# Stage ui run
FROM nginx:${NGINX_IMAGE_TAG} AS ui
COPY --from=ui-build /app/build /usr/share/nginx/html
COPY --from=ui-build /app/manifest.json /usr/share/nginx/html/manifest.json
# The Web CLI WebAssembly program + Go runtime glue, next to the committed
# /cli/worker.js that came from the UI build.
COPY --from=cli-wasm-build /out/ /usr/share/nginx/html/cli/
COPY .docker/nginx/default.conf /etc/nginx/conf.d/default.conf
COPY .docker/nginx/docker-entrypoint.sh /docker-entrypoint.sh

ENTRYPOINT ["/docker-entrypoint.sh"]

CMD [ "nginx", "-g","daemon off;" ]

# Stage ui-and-mobile run
FROM ui AS ui-and-mobile
COPY --from=mobile-build /app/build/app/outputs/flutter-apk/*.apk /usr/share/nginx/html/
