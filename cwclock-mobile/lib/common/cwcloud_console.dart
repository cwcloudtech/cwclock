import 'package:flutter/services.dart';

/// The CWCloud console behind the "Create a CWCloud account" links (the AI
/// subscriptions screen and the assistant's "no subscription" dialog) — the
/// mobile twin of cwclock-ui's cwcloudConsole.js. Overridable at build time with
/// `--dart-define=CWCLOCK_CWCLOUD_CONSOLE_URL=...` (the Dockerfile passes the
/// same-named build arg); blank or unset falls back to the public console.
const defaultCwcloudConsoleUrl = 'https://console.cwcloud.tech';

const _configuredConsoleUrl = String.fromEnvironment('CWCLOCK_CWCLOUD_CONSOLE_URL');

String cwcloudSignupUrl() {
  final raw = _configuredConsoleUrl.trim();
  final base = raw.isNotEmpty ? raw : defaultCwcloudConsoleUrl;
  return '${base.replaceAll(RegExp(r'/+$'), '')}/signup';
}

const _externalUrl = MethodChannel('cwclock/external_url');

/// Opens [url] in the device browser (Android, via MainActivity's channel).
/// Returns false when it couldn't — no browser, or a platform without the
/// channel — so the caller can fall back to copying the link.
Future<bool> openExternalUrl(String url) async {
  try {
    return await _externalUrl.invokeMethod<bool>('open', {'url': url}) ?? false;
  } on MissingPluginException {
    return false;
  } on PlatformException {
    return false;
  }
}
