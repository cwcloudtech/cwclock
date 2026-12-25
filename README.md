# cwclock

Opensource alternative to [Clockify](https://clockify.me) written in Go and react.

A live version is available at [cwclock.me](https://www.cwclock.me).

![cwclock1](./img/cwclock1.png)

![cwclock2](./img/cwclock2.png)

![cwclock3](./img/cwclock3.png)

## Features

* Track time spent on tasks
* Connect to your Google or Outlook calendar
* Manage organizations, clients and project
* Export in PDF or CSV with format compliant with Clockify format
* Export API compliant with Clockify
* Reimport Clockify CSV export files
* Print invoices with daily rates and VAT
* Synchronize you invoices with Google drive or S3/object storage or git repositories
* Automated export job that can send the exports and/or invoices by email or Google drive, S3/object storage or git repositories
* I18N (English and French for now)
* Light/Dark mode
* OpenTelemetry & OpenMetrics (Prometheus) observability
* Append-only audit trail of every access, configuration and time-record change, with a superadmin screen
* OIDC integration with Google OIDC, Github and Keycloak
* MFA with TOTP and Yubikey
* Contact form
* Cli suitable for humain or AI agents with MCP server and web agent modes
* Mobile application for Android (no IOS yet)

## Complet documentation

The complete document's [here](https://www.cwcloud.tech/docs/tutorials/cwclock) (in French's [here](https://www.cwcloud.tech/fr/docs/tutorials/cwclock)).

## Technologies

* [Go](https://go.dev) and [PostgreSQL](https://www.postgresql.org) for the API
* [React](https://react.dev) and [Redux](https://redux.js.org) for the GUI
* [Flutter](https://flutter.dev) for the mobile application
* [Flyway](https://flywaydb.org) for the migrations

## Getting started

### On Kubernetes with the cwclock cli

1. Install `kind` or equivalent (or have a K8S cluster ready), `kubectl` and `helm`

2. Install `cwclock` cli

```shell
brew tap cwclock/cwclock https://gitlab.cwcloud.tech/oss/cwclock.git
brew trust --formula cwclock/cwclock/cwclock
brew install cwclock
```

If you don't have `brew`, refer to [this documentation](https://www.cwcloud.tech/docs/tutorials/cwclock/cli#installation) for your operating system.

3. Run this:

```shell
cwclock bootrap # will install using helm
cwclock bootstrap pfw # will open tunnels
```

### With docker compose in local

The whole stack (PostgreSQL, Flyway migrations, the [cwclock-api](./cwclock-api) backend and the [cwclock-ui](./cwclock-ui) frontend served by nginx) can be started with a single command:

```shell
docker compose up --build --force-recreate
```

This will:
1. Start a PostgreSQL database.
2. Run the SQL migrations from [helm/migrations](./helm/migrations) with Flyway.
3. Build and start the Go backend, listening on `http://localhost:8080`.
4. Build the React frontend and serve it through nginx on
   `http://localhost:3000`, calling the backend directly at the `CWCLOCK_API_URL`
   environment variable.

Once it's up, open [`http://localhost:3000`](http://localhost:3000) in your browser.

A public image is available here `rg.fr-par.scw.cloud/cwclock-t8d7th/cwclock-api:latest`.

## Where you can find this repository ?

* Main repo: https://gitness.cwcloud.tech/oss/cwclock.git
* Github mirror: https://github.com/cwcloudtech/cwclock.git
