package config

import (
	"testing"
	"time"
)

// FCR 3352: an environment switch read the config before it took the lock
// of the write, so a sign-in published in between was lost.
func TestAnEnvironmentSwitchKeepsASignInPublishedBeforeIt(t *testing.T) {
	saveTestDir(t)
	if err := (&Config{AccountID: "old"}).Save(); err != nil {
		t.Fatal(err)
	}
	rc := &RemoteConfig{Default: "dev", Environments: map[string]RemoteEnvironment{"dev": {}}}

	path, unlock, err := lockConfig()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := applyRemoteEnv(rc, "dev")
		done <- err
	}()
	// Time for the switch to reach the lock. A switch that is slower than
	// this passes too, so the wait cannot make the test fail.
	time.Sleep(300 * time.Millisecond)
	signIn := &RoidSignIn{Issuer: "https://id.example.com", PersonID: "p_new", Generation: "2"}
	if err := (&Config{AccountID: "new", Roid: signIn}).saveLocked(path); err != nil {
		t.Fatal(err)
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	got, err := LoadLocal()
	if err != nil {
		t.Fatal(err)
	}
	if got.AccountID != "new" || got.Roid == nil || got.Roid.Generation != "2" {
		t.Errorf("the switch restored the earlier sign-in: account %q, sign-in %+v", got.AccountID, got.Roid)
	}
	if got.Env != "dev" {
		t.Errorf("environment = %q, want dev", got.Env)
	}
}
