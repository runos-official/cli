package cmd

import (
	"testing"

	"github.com/runos-official/cli/internal/signinfixture"
)

func prepareRoidStore(t *testing.T) {
	t.Helper()
	signinfixture.PrepareStore(t)
}

func storeRoidTestPair(t *testing.T, issuer, person, refresh string) string {
	t.Helper()
	return signinfixture.StorePair(t, issuer, person, refresh)
}
