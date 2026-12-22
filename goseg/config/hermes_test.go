package config

import (
	"groundseg/defaults"
	"groundseg/structs"
	"testing"
)

func TestHermesReleaseMetadata(t *testing.T) {
	release := defaults.HermesConfig
	custom := structs.HermesConfig{
		Image:         "example.org/hermes:custom",
		HermesVersion: "custom", HermesAgentRef: "agent",
		TlonAdapterVersion: "custom", TlonAdapterRef: "adapter",
	}
	for _, image := range []string{release.Image, release.Image + "-abcdef@sha256:1234", custom.Image} {
		got := custom
		got.Image = image
		applyHermesDefaults(&got)
		want := release
		if image == custom.Image {
			want = custom
		}
		if got.Image != image || got.HermesVersion != want.HermesVersion || got.HermesAgentRef != want.HermesAgentRef ||
			got.TlonAdapterVersion != want.TlonAdapterVersion || got.TlonAdapterRef != want.TlonAdapterRef {
			t.Errorf("incorrect release metadata for %s", image)
		}
	}
}
