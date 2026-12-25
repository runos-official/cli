package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// ExpectEnvVar names the environment that the caller means to use. A script or an agent sets it, so
// that a failed step to select a configuration can not fall through to the one of the person, which
// can be production. When it is not set, nothing changes.
const ExpectEnvVar = "RUNOS_EXPECT_ENV"

// UnexpectedEnv is the refusal of a command because its environment is not the one that
// ExpectEnvVar names.
type UnexpectedEnv struct {
	reason string
	// NoConfig is true when there is no config file yet, so a config command can not change one.
	NoConfig bool
}

func (e *UnexpectedEnv) Error() string { return e.reason }

// CheckExpectedEnv returns nil when ExpectEnvVar is not set, or when it names the environment in
// force. It reads the config file and the environment variables, and makes no request.
//
// GetEnv decides what is in force. It trusts the label of a config from before the addresses were
// recorded. That is not enough here, because such a label can stand beside the address of another
// environment.
func CheckExpectedEnv() error {
	raw, set := os.LookupEnv(ExpectEnvVar)
	if !set {
		return nil
	}
	want := strings.ToLower(strings.TrimSpace(raw))
	if want == "" {
		return refuseEnv("%s is set but empty. Set it to the name of the environment that you mean, or unset it", ExpectEnvVar)
	}
	dir, err := Dir()
	if err != nil {
		return refuseEnv("%s is %q, but the configuration directory is not known: %v", ExpectEnvVar, want, err)
	}
	where := "Nothing was sent. Check HOME and RUNOS_CONFIG_DIR in this shell"

	cfg, err := LoadLocal()
	switch {
	case errors.Is(err, ErrConfigNotFound) && os.Getenv("RUNOS_API_URL") != "":
		cfg = &Config{}
	case errors.Is(err, ErrConfigNotFound):
		refusal := refuseEnv("%s is %q, but %s has no configuration, so the CLI would use its default environment. %s. If the directory is right, run 'runos config env %s' first",
			ExpectEnvVar, want, dir, where, want)
		refusal.NoConfig = true
		return refusal
	case err != nil:
		return refuseEnv("%s is %q, but the configuration in %s can not be read (%v). %s", ExpectEnvVar, want, dir, err, where)
	}

	have := strings.ToLower(cfg.GetEnv())
	if have != want {
		detail := ""
		if have == EnvCustom {
			detail = " (an address that was set by hand, or by RUNOS_API_URL or CONSOLE_URL)"
		}
		return refuseEnv("%s is %q, but the CLI would use %q%s with the configuration in %s. %s. To use %q on purpose, unset %s",
			ExpectEnvVar, want, have, detail, dir, where, have, ExpectEnvVar)
	}
	if have != EnvCustom && (cfg.EnvAPIURL == "" || cfg.EnvConsoleURL == "" || cfg.NeedsCatalogToClearIssuer()) {
		return refuseEnv("%s is %q, and the configuration in %s has that name but does not record which addresses belong to it. %s. If the directory is right, unset %s, run 'runos config env %s' and set it again",
			ExpectEnvVar, want, dir, where, ExpectEnvVar, want)
	}
	return nil
}

func refuseEnv(format string, args ...any) *UnexpectedEnv {
	return &UnexpectedEnv{reason: fmt.Sprintf(format, args...)}
}
