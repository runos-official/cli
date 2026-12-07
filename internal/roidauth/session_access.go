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

const accessRecordVersion = 1

var accessTokenShape = regexp.MustCompile(`^at_[A-Za-z0-9_-]+$`)

type accessRecord struct {
	Version   int       `json:"version"`
	Binding   string    `json:"binding"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s *Session) accessItem() string { return s.itemBase() + ".access" }

func (s *Session) accessBinding(refresh string, key *Key) string {
	// The lock path defines the configuration scope. The refresh fingerprint
	// also invalidates older records if publishing the new one fails.
	return subjectHash(strings.Join([]string{
		s.Issuer, s.LockPath, s.Client.apiBase, s.Person, key.Thumbprint(), subjectHash(refresh),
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
		!accessTokenShape.MatchString(record.Token) || record.Binding != s.accessBinding(refresh, key) ||
		!s.now().Add(accessSkew).Before(record.ExpiresAt) {
		return accessRecord{}, nil
	}
	return record, nil
}

// publishAccess runs after the refresh token and proof key have committed.
// A cache failure can cost a later refresh. It must preserve the successor.
func (s *Session) publishAccess(tokens Tokens, key *Key, expiresAt time.Time) {
	record := accessRecord{
		Version:   accessRecordVersion,
		Binding:   s.accessBinding(tokens.RefreshToken, key),
		Token:     tokens.AccessToken,
		ExpiresAt: expiresAt.UTC(),
	}
	if raw, err := json.Marshal(record); err == nil {
		_ = s.Store.Set(s.accessItem(), raw)
	}
	s.remember(record, key)
}
