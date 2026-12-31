//go:build windows

package main

// winstoast_windows.go — show an opt-in toast through Windows' own Runtime
// API. The XML travels as base64 in one PowerShell argument, so no user text
// can break out of the script; the AUMID comes from the user's settings.

import (
	"encoding/base64"
	"os/exec"
	"strings"
)

func showWinToast(config *Config, title, message, tag string) {
	if !winToastEnabled(config) {
		return
	}
	aumid, _ := customString(config.Variables.Custom, toastAUMIDKey)
	payload, err := toastPayload(title, message, tag)
	if err != nil {
		return
	}
	script := `$ErrorActionPreference = 'Stop'
$xmlText = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('` +
		base64.StdEncoding.EncodeToString([]byte(payload)) + `'))
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$doc = New-Object Windows.Data.Xml.Dom.XmlDocument
$doc.LoadXml($xmlText)
$toast = [Windows.UI.Notifications.ToastNotification]::new($doc)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('` +
		strings.ReplaceAll(strings.TrimSpace(aumid), "'", "") + `').Show($toast)`
	_ = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).Run()
}
