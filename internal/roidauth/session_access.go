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

const accessRecordVersion = 4

var accessTokenShape = regexp.MustCompile(`^at_[A-Za-z0-9_-]+$`)

type accessRecord struct {
	Version    int       `json:"version"`
	Binding    string    `json:"binding"`
	APIContext string    `json:"api_context"`
	Token      string    `json:"token"`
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

func (s *Session) readAccess(refresh string, key *Key) (accessRecord, error) {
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
		!s.now().Add(accessSkew).Before(record.ExpiresAt) {
		return accessRecord{}, nil
	}
	return record, nil
}

// publishAccess runs after the refresh token and proof key have committed.
// A cache failure can cost a later refresh. It must preserve the successor.
func (s *Session) publishAccess(tokens Tokens, key *Key, issuedAt time.Time) accessRecord {
	apiContext := subjectHash(s.Client.apiBase)
	record := accessRecord{
		Version:    accessRecordVersion,
		Binding:    s.accessBinding(tokens.RefreshToken, key, apiContext),
		APIContext: apiContext,
		Token:      tokens.AccessToken,
		ExpiresAt:  issuedAt.Add(time.Duration(tokens.ExpiresIn) * time.Second).UTC(),
	}
	if raw, err := json.Marshal(record); err == nil {
		_ = s.Store.Set(s.accessItem(), raw)
	}
	return record
}
