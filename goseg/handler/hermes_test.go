package handler

import (
	"bytes"
	"encoding/base64"
	"groundseg/defaults"
	"groundseg/structs"
	"strings"
	"testing"

	"golang.org/x/crypto/scrypt"
)

func TestHermesDashboardPassword(t *testing.T) {
	conf := defaults.HermesConfig
	password := " a dashboard password "
	save := structs.WsHermesAction{Action: "save", DashboardPassword: password}
	if err := applyHermesPayload(save, &conf); err != nil {
		t.Fatal(err)
	}
	hash := conf.DashboardPasswordHash
	fields := strings.Split(hash, "$")
	if len(fields) != 6 || strings.Join(fields[:4], "$") != "scrypt$16384$8$1" {
		t.Fatal("unexpected Hermes password hash format")
	}
	salt, err := base64.StdEncoding.DecodeString(fields[4])
	if err != nil || len(salt) != 16 {
		t.Fatal("invalid dashboard password salt")
	}
	want, err := scrypt.Key([]byte(password), salt, 16384, 8, 1, 32)
	if err != nil {
		t.Fatal(err)
	}
	got, err := base64.StdEncoding.DecodeString(fields[5])
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("dashboard password does not verify")
	}
	if err := applyHermesPayload(structs.WsHermesAction{Action: "update"}, &conf); err != nil || conf.DashboardPasswordHash != hash {
		t.Fatal("updating the image must preserve the dashboard login")
	}
	if err := applyHermesPayload(save, &conf); err != nil || conf.DashboardPasswordHash == hash {
		t.Fatal("setting a password must generate a fresh salt")
	}
}
