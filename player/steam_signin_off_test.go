package main

import (
	"context"
	"errors"
	"net/url"
	"testing"
)

// The Steam-app sign-in presents JukaHub to Steam as the official Android app,
// which got users' Steam accounts flagged as hijacked. While it is switched off
// nothing in it may reach Steam.
func TestSteamAppSignInIsOff(t *testing.T) {
	old := steamAppSignInEnabled
	steamAppSignInEnabled = false
	defer func() { steamAppSignInEnabled = old }()

	ctx := context.Background()
	if steamAppSignInAllowed() {
		t.Fatal("the switch did not turn the sign-in off")
	}
	if _, _, err := steamAccessToken(ctx); !errors.Is(err, errSteamNoToken) {
		t.Errorf("steamAccessToken = %v, want errSteamNoToken", err)
	}
	if _, err := steamAuthCall(ctx, "IAuthenticationService/BeginAuthSessionViaQR/v1", nil, nil); !errors.Is(err, errSteamAppSignInOff) {
		t.Errorf("steamAuthCall = %v, want errSteamAppSignInOff", err)
	}
	if resp, err := steamClientCommSend(ctx, "GetClientAppList", url.Values{}, false); !errors.Is(err, errSteamAppSignInOff) || resp != nil {
		t.Errorf("steamClientCommSend = %v, %v", resp, err)
	}
	if err := steamSignInWithTokens("76561198000000000", "refresh", "access", "name"); !errors.Is(err, errSteamAppSignInOff) {
		t.Errorf("steamSignInWithTokens = %v, want errSteamAppSignInOff", err)
	}
	if steamNoPCText() == "" {
		t.Error("the no-PC text is empty")
	}
}
