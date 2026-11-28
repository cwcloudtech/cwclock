import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../common/cwcloud_console.dart';

/// Opens the CWCloud console signup in the browser; when that isn't possible the
/// link is copied to the clipboard instead and a snackbar says so.
Future<void> openCwcloudSignup(
  BuildContext context,
  String Function(String, [Map<String, String>?]) t,
) async {
  final url = cwcloudSignupUrl();
  final messenger = ScaffoldMessenger.maybeOf(context);
  if (await openExternalUrl(url)) return;
  await Clipboard.setData(ClipboardData(text: url));
  messenger?.showSnackBar(SnackBar(content: Text(t('ai.signupLinkCopied', {'url': url}))));
}
