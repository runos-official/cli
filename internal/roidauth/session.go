package roidauth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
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

const representativeRefreshBytes = 64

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
	return s.itemBaseFor(s.Person)
}

func (s *Session) itemBaseFor(person string) string {
	h := sha256.Sum256([]byte(s.Issuer))
	return hex.EncodeToString(h[:6]) + "." + person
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
// the person; see LoginAndPublish for what its error does.
func (s *Session) Login(ctx context.Context, show func(DeviceStart) error) (Identity, error) {
	return s.LoginAndPublish(ctx, show, nil, nil)
}

// LoginAndPublish runs a device sign-in and ends it in FinishLogin, which says what accept and
// publish do.
//
// show may refuse the sign-in: an error from it is returned as is, before the first poll, so no
// tokens are ever requested for a device code the person was never shown. The code then expires
// unused at the issuer.
func (s *Session) LoginAndPublish(ctx context.Context, show func(DeviceStart) error, accept Accept, publish LoginPublisher) (Identity, error) {
	return s.SignIn(ctx, func(ctx context.Context, key *Key) (Tokens, error) {
		return s.ObtainByCode(ctx, key, nil, show)
	}, accept, publish)
}

// SignIn checks the store and supplies a fresh key to obtain. Even a failed exchange can return
// tokens. Keep signal handling active until the CLI has saved or revoked the credential.
func (s *Session) SignIn(ctx context.Context, obtain func(context.Context, *Key) (Tokens, error), accept Accept, publish LoginPublisher) (Identity, error) {
	ctx, release := cancelOnSignal(ctx)
	defer release()
	if s.Store == nil {
		return Identity{}, &securestore.NoSecureStoreError{Reason: "no secure store"}
	}
	if err := s.checkLoginPrerequisites(); err != nil {
		return Identity{}, err
	}
	key, err := NewKey()
	if err != nil {
		return Identity{}, err
	}
	if ctx.Err() != nil {
		return Identity{}, ErrSignInInterrupted
	}
	tokens, err := obtain(ctx, key)
	if err != nil {
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			err = ErrSignInInterrupted
		}
		return Identity{}, s.discard(tokens, err)
	}
	return s.finishLogin(ctx, tokens, key, accept, publish)
}

// ObtainByCode polls an existing request or starts one when start is nil.
func (s *Session) ObtainByCode(ctx context.Context, key *Key, start *DeviceStart, show func(DeviceStart) error) (Tokens, error) {
	if start == nil {
		d, err := s.Client.StartDevice(key)
		if err != nil {
			return Tokens{}, fmt.Errorf("could not start the sign-in: %w", err)
		}
		start = &d
	}
	if err := ctx.Err(); err != nil {
		return Tokens{}, err
	}
	if show != nil {
		if err := show(*start); err != nil {
			return Tokens{}, err
		}
	}
	return s.Client.PollDevice(ctx, *start, key, s.OnPending)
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
	return s.BearerContext(context.Background())
}

// BearerContext is Bearer that ends with ctx: in the wait for the session lock, and before a renewal
// is sent. A renewal that was sent runs to its end, because its answer holds the only copy of the
// next refresh token. So a caller that must not wait for it calls this beside its own work.
func (s *Session) BearerContext(ctx context.Context) (string, error) {
	access, _, err := s.bearerWithKey(ctx)
	return access, err
}

func (s *Session) bearerWithKey(ctx context.Context) (access string, key *Key, err error) {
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
	unlock, err := filelock.LockContext(ctx, s.LockPath)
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
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	access, err = s.renewAccess(ctx, string(rt), key)
	return access, key, err
}

func (s *Session) renewAccess(ctx context.Context, rt string, key *Key) (string, error) {
	if err := s.checkCredentialWrite(map[string]int{s.refreshItem(): max(len(rt), representativeRefreshBytes)}); err != nil {
		return "", err
	}
	started := s.now()
	// CheckWrite can block. Once sent, the renewal must finish to save the rotated token.
	if err := ctx.Err(); err != nil {
		return "", err
	}
	tokens, err := s.Client.Refresh(rt, key)
	if err != nil {
		var oe *Error
		if errors.As(err, &oe) && (oe.Code == "invalid_grant" || oe.Code == "invalid_token") {
			// The family is gone on the server. Keeping the spent secret
			// would only make every later command fail the same way.
			_ = s.deleteSignIn(s.keyItem(), s.refreshItem())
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
	var publication string
	if s.LockPath != "" {
		publication = rand.Text()
	}
	record := s.publishAccess(tokens, key, started, publication)
	s.remember(record, key)
	if !s.now().Before(record.ExpiresAt) {
		return "", errors.New("the access token expired before it could be used. Retry the command")
	}
	return record.Token, nil
}

func (s *Session) checkLoginPrerequisites() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := filelock.Lock(s.LockPath)
	if err != nil {
		return err
	}
	defer unlock()

	// The person is unknown before authorization. Allow space for two new
	// items with the longest supported name, outside the real item namespace.
	base := "." + strings.Repeat("x", 12+63)
	return s.checkCredentialWrite(map[string]int{
		base + ".refresh": representativeRefreshBytes,
		base + ".key":     ed25519.SeedSize,
	})
}

func (s *Session) checkCredentialWrite(itemSizes map[string]int) error {
	if store, ok := s.Store.(interface{ CheckWrite(map[string]int) error }); ok {
		if err := store.CheckWrite(itemSizes); err != nil {
			return fmt.Errorf("could not validate the credential store: %w", err)
		}
	}
	return nil
}

// Identity reads who this session signs in as.
func (s *Session) Identity() (Identity, error) {
	access, key, err := s.bearerWithKey(context.Background())
	if err != nil {
		return Identity{}, err
	}
	return s.Client.identity(context.Background(), access, key)
}
