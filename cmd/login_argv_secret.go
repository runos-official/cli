package cmd

import (
	"fmt"
	"io"

	"github.com/runos-official/cli/internal/auth"

	"github.com/spf13/pflag"
)

/*
A secret on the command line, for `runos login --api-key` and `runos login preauth --token`.

FCR 1573. A value in argv lands in shell history and in the process list. --api-key given with no
value reads the credential from RUNOS_API_KEY instead. pflag takes the next argument as a value
only when the flag has no NoOptDefVal, so a bare --api-key needs one. With it set, the documented
form `--api-key <credential>` leaves the credential as the one positional argument, and
resolveLoginAPIKey takes it from there, so no existing script breaks.
*/

// loginAPIKeyFromEnv is the --api-key value for the flag given with no value. Help shows it as
// [="$RUNOS_API_KEY"], which names the source.
const loginAPIKeyFromEnv = "$" + auth.APIKeyEnvVar

func registerLoginAPIKeyFlag(flags *pflag.FlagSet) {
	flags.String("api-key", "", "Authenticate with a credential (a personal access token or an account API key) instead of the browser flow; with no value, read it from "+auth.APIKeyEnvVar+"; pair with --account-id")
	flags.Lookup("api-key").NoOptDefVal = loginAPIKeyFromEnv
}

/*
resolveLoginAPIKey returns the credential for `runos login --api-key`, and whether it came from
argv. An empty flag value is the browser sign-in, as before: it returns "" and no error.
*/
func resolveLoginAPIKey(flagValue string, args []string, getenv func(string) string) (string, bool, error) {
	if flagValue != loginAPIKeyFromEnv {
		return flagValue, flagValue != "", nil
	}
	switch len(args) {
	case 0:
		key := getenv(auth.APIKeyEnvVar)
		if key == "" {
			return "", false, fmt.Errorf("--api-key with no value reads the credential from %s, which is not set", auth.APIKeyEnvVar)
		}
		return key, false, nil
	case 1:
		return args[0], true, nil
	default:
		return "", false, fmt.Errorf("--api-key takes one credential; got %d arguments", len(args))
	}
}

// warnSecretInArgv tells the person that a secret went through argv, and what to use instead.
func warnSecretInArgv(w io.Writer, flag, instead string) {
	fmt.Fprintf(w, "Warning: %s was passed on the command line, where shell history and the process list can record it.", flag)
	if instead != "" {
		fmt.Fprintf(w, " %s", instead)
	}
	fmt.Fprintln(w)
}
