package system

import (
	"slices"
	"testing"
)

func TestWifiConnectArgs(t *testing.T) {
	for _, tc := range []struct {
		name     string
		password string
		want     []string
	}{
		{"open", "", []string{"dev", "wifi", "connect", "Guest Wi-Fi"}},
		{"protected", " a passphrase ", []string{"dev", "wifi", "connect", "Guest Wi-Fi", "password", " a passphrase "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := wifiConnectArgs("Guest Wi-Fi", tc.password); !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
