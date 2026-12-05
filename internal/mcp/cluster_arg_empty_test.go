package mcp

import (
	"strings"
	"testing"
)

// Ruling K1a: exactly cid="" is a value where no default cluster is filled in and the manifest
// declares the empty value of the cid field. K1 refuses every other shape there too.

const emptyDeclaredName = "provider_servers_metal3-cluster"

func TestDeclaredEmptyCIDIsSentAsTheBodyField(t *testing.T) {
	for _, saved := range []string{savedCluster, ""} {
		t.Run("default="+saved, func(t *testing.T) {
			f := newClusterArgFixture(t, saved)
			result := callTool(t, f.server(clusterArgManifest(), "write", saved), emptyDeclaredName,
				map[string]any{"sid": "s1", "cid": ""})
			if result.IsError {
				t.Fatalf("the declared empty value was refused: %s", result.Content[0].Text)
			}
			want := `POST /acct1/provider/servers/s1/metal3-cluster {"cid":""}`
			if got := strings.Join(f.sent(), "\n"); got != want {
				t.Errorf("requests = %q, want %q", got, want)
			}
		})
	}
}

// The same command refuses every other shape, and its refusal never asks to leave cid out:
// the server of this route reads an absent cid as "clear".
func TestDeclaredEmptyCIDCommandRefusesEveryOtherShape(t *testing.T) {
	for label, cid := range invalidCIDs() {
		if label == "empty" {
			continue
		}
		t.Run(label, func(t *testing.T) {
			f := newClusterArgFixture(t, savedCluster)
			result := callTool(t, f.server(clusterArgManifest(), "write", savedCluster), emptyDeclaredName,
				map[string]any{"sid": "s1", "cid": cid})
			text := assertClusterRefusal(t, f, result)
			assertToolHolds(t, text, `Pass a cluster id as a string, or exactly "" for the empty value that this command declares`)
			// A refusal of blanks must not call them the empty string that it then offers.
			if label == "blanks" {
				assertToolHolds(t, text, "because it is a blank string")
			}
			if strings.Contains(text, "leave cid out") {
				t.Errorf("the refusal asks to leave cid out: %s", text)
			}
		})
	}
}

func TestDeclaredEmptyCIDGivesNoExceptionOnAClusterEndpoint(t *testing.T) {
	f := newClusterArgFixture(t, savedCluster)
	result := callTool(t, f.server(clusterArgManifest(), "write", savedCluster), "services_valkey_label",
		map[string]any{"id": "x1", "cid": ""})
	text := assertClusterRefusal(t, f, result)
	assertToolHolds(t, text, "because it is an empty string", "leave cid out to use the default cluster")
}

// A command that requires the field and declares no empty value is not told to leave it out.
func TestRequiredAccountCIDRefusalAsksForAnID(t *testing.T) {
	f := newClusterArgFixture(t, savedCluster)
	result := callTool(t, f.server(clusterArgManifest(), "write", savedCluster), "domains_add", map[string]any{"cid": ""})
	text := assertClusterRefusal(t, f, result)
	assertToolHolds(t, text, "Pass a cluster id as a string: this tool applies no default cluster")
	for _, unwanted := range []string{"leave cid out", `exactly ""`} {
		if strings.Contains(text, unwanted) {
			t.Errorf("the refusal holds %q: %s", unwanted, text)
		}
	}
}
