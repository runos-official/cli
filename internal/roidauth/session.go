package roidauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"

	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

// StoreService is the OS credential store service name for roid secrets.
const StoreService = "runos-cli-roid"

// ErrNotSignedIn means this install holds no roid sign-in.
var ErrNotSignedIn = errors.New("not signed in: run 'runos login'")

// ErrSessionEnded means roid ended the sign-in: logged out elsewhere,
// revoked by an admin, past its maximum age, or a spent refresh token was
// presented again and roid revoked the whole family.
var ErrSessionEnded = errors.New("your sign-in has ended: run 'runos login' to sign in again")

// accessSkew renews an access token this long before roid would refuse it.
const accessSkew = 30 * time.Second

var personIDShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)

// Session is one CLI profile's sign-in to one Roid issuer. Store protects
// the tokens and key seed that the profile's processes share.
type Session struct {
	Issuer string
	// Person is the signed-in person id, from the CLI config. Empty before
	// Login and after Logout.
	Person string
	Store  securestore.Store
	// LockPath orders credential changes across CLI processes.
	// Take this lock with mu held, before calling the store.
	LockPath string
	Client   *Client
	// ProofHosts are the hosts (host:port) the proof transport may send
	// access proofs to: the RunOS API and the issuer.
	ProofHosts []string
	// OnPending runs after each authorization_pending poll during Login.
	OnPending func()

	mu     sync.Mutex
	access string
	key    *Key
}

func (s *Session) now() time.Time {
	if s.Client != nil && s.Client.Now != nil {
		return s.Client.Now()
	}
	return time.Now()
}

// itemBase names this session's store items. The issuer is part of the
// name, so a sign-in to one environment never answers for another.
func (s *Session) itemBase() string {
	h := sha256.Sum256([]byte(s.Issuer))
	return hex.EncodeToString(h[:6]) + "." + s.Person
}

func (s *Session) refreshItem() string { return s.itemBase() + ".refresh" }
func (s *Session) keyItem() string     { return s.itemBase() + ".key" }

// remember registers an access token with the proof transport. The caller
// holds s.mu.
func (s *Session) remember(record accessRecord, key *Key) {
	s.access, s.key = record.Token, key
	defaultRegistry.add(s, record.Token, key, record.ExpiresAt, s.ProofHosts...)
}

func (s *Session) forgetAccess() {
	defaultRegistry.removeOwner(s)
	s.access, s.key = "", nil
}

// Login runs the device flow with a fresh key, stores the result and
// returns who signed in. show gets the code and link to put in front of
// the person.
func (s *Session) Login(ctx context.Context, show func(DeviceStart)) (Identity, error) {
	if s.Store == nil {
		return Identity{}, &securestore.NoSecureStoreError{Reason: "no secure store"}
	}
	if err := s.checkCredentialWrite(); err != nil {
		return Identity{}, err
	}
	key, err := NewKey()
	if err != nil {
		return Identity{}, err
	}
	start, err := s.Client.StartDevice(key)
	if err != nil {
		return Identity{}, fmt.Errorf("could not start the sign-in: %w", err)
	}
	if show != nil {
		show(start)
	}
	tokens, err := s.Client.PollDevice(ctx, start, key, s.OnPending)
	if err != nil {
		return Identity{}, err
	}
	issuedAt := s.now()
	id, err := s.Client.identity(tokens.AccessToken, key)
	if err != nil {
		return Identity{}, fmt.Errorf("signed in, but could not read who you are: %w", err)
	}
	if !personIDShape.MatchString(id.PersonID) {
		return Identity{}, fmt.Errorf("the identity service returned an unexpected person id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := filelock.Lock(s.LockPath)
	if err != nil {
		return Identity{}, err
	}
	defer unlock()
	if s.Person != id.PersonID {
		s.forgetAccess()
	}
	s.Person = id.PersonID
	if err := s.Store.Set(s.refreshItem(), []byte(tokens.RefreshToken)); err != nil {
		return Identity{}, err
	}
	if err := s.Store.Set(s.keyItem(), key.Seed()); err != nil {
		_ = s.Store.Delete(s.refreshItem())
		return Identity{}, err
	}
	s.remember(s.publishAccess(tokens, key, issuedAt), key)
	return id, nil
}

// CaptureRefresh returns a copy of the stored refresh token of this sign-in, or nil when there is
// none. It changes nothing. A caller that is about to replace this sign-in reads it first: the new
// sign-in of the same person writes to the same store slots, so the old token is gone from the
// store the moment the new one is saved, and the server still holds its family.
func (s *Session) CaptureRefresh() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Person == "" || s.Store == nil {
		return nil
	}
	rt, err := s.Store.Get(s.refreshItem())
	if err != nil || len(rt) == 0 {
		return nil
	}
	return rt
}

// Release forgets this session in memory only: the access token, the key and the person. It never
// touches the store or the server. A caller uses it when another sign-in now owns the stored
// secrets, so a later lookup builds a new session from them instead of answering with this one.
func (s *Session) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgetAccess()
	s.Person = ""
}

// RevokeCaptured revokes on the server the token family of a refresh token read earlier with
// CaptureRefresh. It changes no local secret. The server's answer is returned so the caller can
// say that the revoke was not confirmed.
func (s *Session) RevokeCaptured(token []byte) error {
	if len(token) == 0 || s.Client == nil {
		return nil
	}
	if err := s.Client.Logout(string(token)); err != nil {
		return fmt.Errorf("the previous sign-in could not be revoked on the server: %w", err)
	}
	return nil
}

// SignedInPerson is the person this session signs in as, empty after Logout or before a sign-in.
func (s *Session) SignedInPerson() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Person
}

// Bearer returns an access token to send. It reuses a fresh protected token
// or renews it under the session lock shared by CLI processes.
func (s *Session) Bearer() (string, error) {
	access, _, err := s.bearerWithKey()
	return access, err
}

func (s *Session) bearerWithKey() (access string, key *Key, err error) {
	// A waiter can use a still-valid token published while it waited.
	requestedAt := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() {
		if err != nil {
			s.forgetAccess()
		}
	}()
	if s.Person == "" || s.Store == nil {
		return "", nil, ErrNotSignedIn
	}
	unlock, err := filelock.Lock(s.LockPath)
	if err != nil {
		return "", nil, err
	}
	defer unlock()
	rt, err := s.Store.Get(s.refreshItem())
	if errors.Is(err, securestore.ErrNotFound) {
		defaultRegistry.invalidate(s.proofScope())
		return "", nil, ErrNotSignedIn
	}
	if err != nil {
		return "", nil, fmt.Errorf("could not read your sign-in from the credential store: %w", err)
	}
	if len(rt) == 0 {
		defaultRegistry.invalidate(s.proofScope())
		return "", nil, ErrNotSignedIn
	}
	seed, err := s.Store.Get(s.keyItem())
	if err != nil {
		if errors.Is(err, securestore.ErrNotFound) {
			defaultRegistry.invalidate(s.proofScope())
		}
		return "", nil, fmt.Errorf("could not read your sign-in key from the credential store: %w", err)
	}
	key, err = KeyFromSeed(seed)
	if err != nil {
		return "", nil, err
	}
	record, err := s.readAccess(string(rt), key, requestedAt)
	if err != nil {
		return "", nil, err
	}
	if record.Token != "" {
		s.remember(record, key)
		if s.now().Before(record.ExpiresAt) {
			return record.Token, key, nil
		}
	}
	access, err = s.renewAccess(string(rt), key)
	return access, key, err
}

func (s *Session) renewAccess(rt string, key *Key) (string, error) {
	if err := s.checkCredentialWrite(); err != nil {
		return "", err
	}
	started := s.now()
	tokens, err := s.Client.Refresh(rt, key)
	if err != nil {
		var oe *Error
		if errors.As(err, &oe) && (oe.Code == "invalid_grant" || oe.Code == "invalid_token") {
			// The family is gone on the server. Keeping the spent secret
			// would only make every later command fail the same way.
			_ = s.Store.Delete(s.refreshItem())
			_ = s.Store.Delete(s.keyItem())
			_ = s.Store.Delete(s.accessItem())
			defaultRegistry.invalidate(s.proofScope())
			return "", fmt.Errorf("%w (%s)", ErrSessionEnded, oe.Description)
		}
		return "", err
	}
	// If this write fails the rotated token is lost and the person signs
	// in again. That is safe: the old token is already spent.
	if err := s.Store.Set(s.refreshItem(), []byte(tokens.RefreshToken)); err != nil {
		return "", err
	}
	record := s.publishAccess(tokens, key, started)
	s.remember(record, key)
	if !s.now().Before(record.ExpiresAt) {
		return "", errors.New("the access token expired before it could be used. Retry the command")
	}
	return record.Token, nil
}

func (s *Session) checkCredentialWrite() error {
	if store, ok := s.Store.(interface{ CheckWrite() error }); ok {
		if err := store.CheckWrite(); err != nil {
			return fmt.Errorf("could not validate the credential store: %w", err)
		}
	}
	return nil
}

// Identity reads who this session signs in as.
func (s *Session) Identity() (Identity, error) {
	access, key, err := s.bearerWithKey()
	if err != nil {
		return Identity{}, err
	}
	return s.Client.identity(access, key)
}
