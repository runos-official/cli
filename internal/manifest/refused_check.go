package manifest

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/cache"
	"github.com/runos-official/cli/internal/config"
)

const refusedCheckCacheKey = "manifest_refused"

// refusedCheck is the last refusal of the server, and a digest of the sign-in that met it. The
// pause after a refusal covers that sign-in only (FCR 1390).
type refusedCheck struct {
	SignIn  string `json:"signIn"`
	Status  int    `json:"status"`
	Message string `json:"message,omitempty"`
}

// signIn is a digest of what a refusal depends on: the credential, the account and the API
// address. It is "" when the config cannot be read.
func (l *Loader) signIn() string {
	cfg, err := config.Load()
	if err != nil {
		return ""
	}
	parts := []string{string(auth.Kind(cfg)), os.Getenv(auth.APIKeyEnvVar), cfg.APIKey, cfg.SignedInAt, cfg.GetAccountID(), l.apiAddress()}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\n"))))
}

// rememberRefusal starts the pause when err is a refusal of this sign-in.
func (l *Loader) rememberRefusal(err error) {
	signIn := ""
	if refusedSession(err) {
		signIn = l.signIn()
	}
	if signIn == "" {
		return
	}
	check := refusedCheck{SignIn: signIn, Status: http.StatusUnauthorized}
	var status *StatusError
	if errors.As(err, &status) {
		check.Status, check.Message = status.Status, status.Message
	}
	if data, err := json.Marshal(check); err == nil {
		_ = cache.NewManager(l.configDir).Set(refusedCheckCacheKey, string(data), refusedCheckTTL)
	}
}

// pausedRefusal returns the refusal that this sign-in met a moment ago, or nil.
func (l *Loader) pausedRefusal() *StatusError {
	data, ok := cache.NewManager(l.configDir).Get(refusedCheckCacheKey)
	var check refusedCheck
	if !ok || json.Unmarshal([]byte(data), &check) != nil || check.SignIn != l.signIn() {
		return nil
	}
	return &StatusError{Status: check.Status, Message: check.Message}
}

// ForgetChecks makes the next Load ask the server, whatever the last check said.
func (l *Loader) ForgetChecks() {
	manager := cache.NewManager(l.configDir)
	_ = manager.Delete(versionCheckCacheKey)
	_ = manager.Delete(refusedCheckCacheKey)
}

// LoadAfterSignIn is Load for a sign-in that was just made. It always asks the server.
func (l *Loader) LoadAfterSignIn() (*Manifest, error) {
	l.ForgetChecks()
	return l.Load()
}
