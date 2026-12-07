package roidauth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/securestore"
)

const accessRecordVersion = 2

var accessTokenShape = regexp.MustCompile(`^at_[A-Za-z0-9_-]+$`)

type accessRecord struct {
	Version    int       `json:"version"`
	Binding    string    `json:"binding"`
	APIContext string    `json:"api_context"`
	Token      string    `json:"token"`
	RenewAt    time.Time `json:"renew_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

func (s *Session) accessItem() string { return s.itemBase() + ".access" }

func (s *Session) accessBinding(refresh string, key *Key, apiContext string) string {
	// The lock path defines the configuration scope. The refresh fingerprint
	// also invalidates older records if publishing the new one fails.
	return subjectHash(strings.Join([]string{
		s.Issuer, s.LockPath, s.Person, key.Thumbprint(), subjectHash(refresh), apiContext,
	}, "\x00"))
}

func (s *Session) readAccess(refresh string, key *Key, requestedAt time.Time) (accessRecord, error) {
	raw, err := s.Store.Get(s.accessItem())
	if errors.Is(err, securestore.ErrNotFound) {
		return accessRecord{}, nil
	}
	if err != nil {
		var corrupt base64.CorruptInputError
		if errors.As(err, &corrupt) {
			return accessRecord{}, nil
		}
		return accessRecord{}, fmt.Errorf("could not read cached access from the credential store: %w", err)
	}
	var record accessRecord
	if json.Unmarshal(raw, &record) != nil || record.Version != accessRecordVersion ||
		!accessTokenShape.MatchString(record.Token) || record.APIContext == "" ||
		record.Binding != s.accessBinding(refresh, key, record.APIContext) ||
		record.RenewAt.After(record.ExpiresAt) ||
		!requestedAt.Before(record.RenewAt) || !s.now().Before(record.ExpiresAt) {
		return accessRecord{}, nil
	}
	s.bindAccessToAPI(&record, refresh, key)
	return record, nil
}

// bindAccessToAPI changes the local mapping of a verified family token.
// Roid issues tokens for the family. The proof transport binds each use
// to the configured request target.
func (s *Session) bindAccessToAPI(record *accessRecord, refresh string, key *Key) {
	apiContext := subjectHash(s.Client.apiBase)
	if record.APIContext == apiContext {
		return
	}
	record.APIContext = apiContext
	record.Binding = s.accessBinding(refresh, key, apiContext)
	if raw, err := json.Marshal(record); err == nil {
		_ = s.Store.Set(s.accessItem(), raw)
	}
}

// publishAccess runs after the refresh token and proof key have committed.
// A cache failure can cost a later refresh. It must preserve the successor.
func (s *Session) publishAccess(tokens Tokens, key *Key, issuedAt time.Time) {
	lifetime := time.Duration(tokens.ExpiresIn) * time.Second
	expiresAt := issuedAt.Add(lifetime).UTC()
	renewAt := expiresAt
	// Roid can return a token that is already inside the renewal margin.
	// Honor its expiry instead of immediately spending another refresh token.
	if lifetime > accessSkew {
		renewAt = expiresAt.Add(-accessSkew)
	}
	record := accessRecord{
		Version:   accessRecordVersion,
		Token:     tokens.AccessToken,
		RenewAt:   renewAt,
		ExpiresAt: expiresAt,
	}
	s.bindAccessToAPI(&record, tokens.RefreshToken, key)
	s.remember(record, key)
}
