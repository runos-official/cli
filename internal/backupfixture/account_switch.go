package backupfixture

import (
	"bytes"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// The scenarios of one confirmation while a second shell changes the saved sign-in. The command
// line and the MCP server run the same table, so the two surfaces cannot differ.

// DeleteKind is the confirmed call that a scenario starts.
type DeleteKind string

// The three confirmed calls: a cluster delete and a service delete with the backup option, and
// a delete of backup files by owner.
const (
	ClusterDeleteKind DeleteKind = "cluster delete"
	ServiceDeleteKind DeleteKind = "service delete"
	BackupDeleteKind  DeleteKind = "backup delete"
)

const (
	clusterDeletePath = "/" + AccountID + "/clusters/" + ClusterID
	serviceDeletePath = "/" + AccountID + "/" + ClusterID + "/services/postgresql/" + ServiceID

	sentCluster = "DELETE " + clusterDeletePath + "?deleteBackups=true"
	sentService = "DELETE " + serviceDeletePath + "?deleteBackups=true"

	postClusterOwner = "POST " + DeletePath + ` {"ownerId":"abc123","ownerKind":"cluster","trigger":"cluster_delete"}`
	postServiceOwner = "POST " + DeletePath + ` {"ownerId":"postgresql-ab123","ownerKind":"service","trigger":"cluster_delete"}`
	postAfterService = "POST " + DeletePath + ` {"ownerId":"postgresql-ab123","ownerKind":"service","trigger":"service_delete"}`
	postDirect       = "POST " + DeletePath + ` {"ownerId":"abc123","ownerKind":"cluster"}`

	keptCluster = "  cluster abc123 in integration intg1"
	keptService = "  service postgresql-ab123 in integration intg1"

	movedAccount = "The saved account changed to " + OtherAccountID + " while this command ran. The confirmation was for account " + AccountID + "."
	movedAddress = "The saved API address changed to "
	noFurther    = "No further delete of backup files was sent."
	switchBack   = "switch to account " + AccountID
	// offered starts the line of a delete command that the owner list offers.
	offered = "    delete: "

	// loopback starts the address of every fake, and of nothing that holds a credential.
	loopback = "http://127.0.0.1:"
)

// urlCredentials are the parts of the API addresses with credentials that no report holds.
var urlCredentials = []string{"confirmed-user", "confirmed-secret", "current-user", "current-secret"}

// withCredential is address with a user and a password in front of its host.
func withCredential(address, name string) string {
	return strings.Replace(address, "://", "://"+name+"-user:"+name+"-secret@", 1)
}

func followed(jobID string) []string {
	return []string{"GET /jobs/" + jobID, "GET /jobs/" + jobID + "/workitems"}
}

func read(deletionID string) []string { return []string{"GET " + DeletionPath(deletionID)} }

func sequence(parts ...any) []string {
	var lines []string
	for _, part := range parts {
		switch value := part.(type) {
		case string:
			lines = append(lines, value)
		case []string:
			lines = append(lines, value...)
		}
	}
	return lines
}

// Scenario is one run of a confirmed call.
type Scenario struct {
	Name string
	Kind DeleteKind
	// SwitchAt is the method and path of the request that the second shell acts on. Empty
	// means that nothing changes.
	SwitchAt string
	// ToOtherAPI changes only the saved API address. Else the saved account changes.
	ToOtherAPI bool
	// EnvAccount sets RUNOS_ACCOUNT_ID, which wins over the saved account.
	EnvAccount bool
	// LostJob makes the follow of the owner delete job fail: the job is not found.
	LostJob bool
	// LostDeleteJob makes the follow of the first delete by owner fail: the job is not found.
	LostDeleteJob bool
	// LostWorkItems makes the first read of the work items of that job fail, after the job
	// itself was read in its final state.
	LostWorkItems bool
	// TwoPages gives the first deletion a second page of results.
	TwoPages bool
	// SwitchBack saves the confirmed sign-in again as soon as the report first names the
	// change, as a second shell that switches back does.
	SwitchBack bool
	// URLCredentials puts a user and a password into the confirmed and into the new API
	// address.
	URLCredentials bool
	// AndAPI changes the API address together with the account.
	AndAPI bool
	// OnlyCredential changes nothing but a credential in the query of the API address. A user name
	// or password is no part of the address in force (FCR 3288).
	OnlyCredential bool
	// Requests are all the requests that the account of the confirmation receives, in order.
	Requests []string
	// Holds and Lacks are texts of the report together with the error.
	Holds, Lacks []string
	Fails        bool
}

// SignInScenarios returns the table. Its first rows change nothing, and their request lists
// are the lists that a client without a bound sign-in sends too.
func SignInScenarios() []Scenario {
	clusterAll := sequence(sentCluster, postClusterOwner, followed(DeleteJobID), read("del-1"),
		postServiceOwner, followed(SecondJobID), read("del-2"))
	serviceAll := sequence(sentService, followed(ServiceJobID), postAfterService, followed(SecondJobID), read("del-2"))
	directAll := sequence(postDirect, followed(DeleteJobID), read("del-1"))
	switchOnCluster := "DELETE " + clusterDeletePath
	switchOnService := "DELETE " + serviceDeletePath
	firstRead := "GET " + DeletionPath("del-1")
	return []Scenario{
		{Name: "no change: cluster delete", Kind: ClusterDeleteKind, Requests: clusterAll},
		{Name: "no change: service delete", Kind: ServiceDeleteKind, Requests: serviceAll},
		{Name: "no change: backup delete", Kind: BackupDeleteKind, Requests: directAll},
		{Name: "no change: backup delete with two pages", Kind: BackupDeleteKind, TwoPages: true,
			Requests: sequence(directAll, "GET "+DeletionPath("del-1")+"?cursor=p2")},
		{Name: "RUNOS_ACCOUNT_ID holds the account", Kind: ClusterDeleteKind, EnvAccount: true,
			SwitchAt: switchOnCluster, Requests: clusterAll},

		{Name: "account: during the cluster delete", Kind: ClusterDeleteKind, SwitchAt: switchOnCluster,
			Requests: sequence(sentCluster), Fails: true, Lacks: []string{offered},
			Holds: []string{movedAccount, noFurther, keptCluster, keptService, switchBack,
				"the cluster is deleted", "2 of 2 backup deletes were not sent"}},
		{Name: "account: during the first delete by owner", Kind: ClusterDeleteKind, SwitchAt: "POST " + DeletePath,
			Requests: sequence(sentCluster, postClusterOwner), Fails: true, Lacks: []string{keptCluster},
			Holds: []string{movedAccount, noFurther, keptService, "did not follow its job to the end",
				"1 of 2 backup deletes were not sent", "1 sent delete did not complete"}},
		{Name: "account: during the follow of the first delete by owner", Kind: ClusterDeleteKind,
			SwitchAt: "GET /jobs/" + DeleteJobID,
			Requests: sequence(sentCluster, postClusterOwner, followed(DeleteJobID)), Fails: true, Lacks: []string{keptCluster},
			Holds: []string{movedAccount, "the deletion was not read", noFurther, keptService,
				"1 of 2 backup deletes were not sent"}},
		{Name: "account: between two deletes by owner", Kind: ClusterDeleteKind, SwitchAt: firstRead,
			Requests: sequence(sentCluster, postClusterOwner, followed(DeleteJobID), read("del-1")), Fails: true,
			Lacks: []string{keptCluster},
			Holds: []string{movedAccount, noFurther, keptService, "Do not run a delete command that is printed above",
				"1 of 2 backup deletes were not sent"}},
		{Name: "account: between two pages of a deletion", Kind: ClusterDeleteKind, TwoPages: true, SwitchAt: firstRead,
			Requests: sequence(sentCluster, postClusterOwner, followed(DeleteJobID), read("del-1")), Fails: true,
			Holds: []string{movedAccount, "The rest of the results were not read", switchBack, keptService}},
		{Name: "account: during the last read, when no delete remains", Kind: ClusterDeleteKind,
			SwitchAt: "GET " + DeletionPath("del-2"), Requests: clusterAll, Lacks: []string{noFurther}},

		{Name: "account: during the service delete, before the first poll", Kind: ServiceDeleteKind, SwitchAt: switchOnService,
			Requests: sequence(sentService), Fails: true, Lacks: []string{offered},
			Holds: []string{movedAccount, "did not follow delete job " + ServiceJobID, "No delete of backup files was sent.",
				"The backup files that job " + ServiceJobID + " was to delete stay", switchBack}},
		{Name: "account: during the follow of the service delete", Kind: ServiceDeleteKind, SwitchAt: "GET /jobs/" + ServiceJobID,
			Requests: sequence(sentService, followed(ServiceJobID)), Fails: true, Lacks: []string{offered},
			Holds: []string{movedAccount, noFurther, keptService, "the service is deleted", "1 of 1 backup deletes were not sent"}},
		{Name: "account: during a follow that then fails", Kind: ServiceDeleteKind, SwitchAt: "GET /jobs/" + ServiceJobID,
			LostJob: true, Requests: sequence(sentService, "GET /jobs/"+ServiceJobID), Fails: true,
			Holds: []string{movedAccount, "job not found", "No delete of backup files was sent.", switchBack}},

		{Name: "account: during a backup delete, before the first poll", Kind: BackupDeleteKind, SwitchAt: "POST " + DeletePath,
			Requests: sequence(postDirect), Fails: true,
			Holds: []string{movedAccount, "was sent to account " + AccountID, "did not follow its job to the end", switchBack}},
		{Name: "account: during the follow of a backup delete", Kind: BackupDeleteKind, SwitchAt: "GET /jobs/" + DeleteJobID,
			Requests: sequence(postDirect, followed(DeleteJobID)),
			Holds:    []string{movedAccount, "the deletion was not read", switchBack}},
		{Name: "account: between two pages of a backup delete", Kind: BackupDeleteKind, TwoPages: true, SwitchAt: firstRead,
			Requests: directAll,
			Holds:    []string{movedAccount, "The rest of the results were not read", switchBack}},

		// A change that the client saw stays seen: a switch back lets no later delete go out.
		{Name: "switched back: after the follow of the first delete was refused", Kind: ClusterDeleteKind, SwitchBack: true,
			SwitchAt: "POST " + DeletePath, Requests: sequence(sentCluster, postClusterOwner), Fails: true, Lacks: []string{keptCluster},
			Holds: []string{movedAccount, noFurther, keptService, "1 of 2 backup deletes were not sent", "1 sent delete did not complete"}},
		{Name: "switched back: after the read of the first deletion was refused", Kind: ClusterDeleteKind, SwitchBack: true,
			SwitchAt: "GET /jobs/" + DeleteJobID,
			Requests: sequence(sentCluster, postClusterOwner, followed(DeleteJobID)), Fails: true, Lacks: []string{keptCluster},
			Holds: []string{movedAccount, "the deletion was not read", noFurther, keptService, "1 of 2 backup deletes were not sent"}},
		{Name: "switched back: after a later page was refused", Kind: ClusterDeleteKind, SwitchBack: true, TwoPages: true,
			SwitchAt: firstRead, Requests: sequence(sentCluster, postClusterOwner, followed(DeleteJobID), read("del-1")), Fails: true,
			Holds: []string{movedAccount, "The rest of the results were not read", noFurther, keptService, "1 of 2 backup deletes were not sent"}},
		{Name: "switched back: after a follow that failed", Kind: ClusterDeleteKind, SwitchBack: true, LostDeleteJob: true,
			SwitchAt: "GET /jobs/" + DeleteJobID, Requests: sequence(sentCluster, postClusterOwner, "GET /jobs/"+DeleteJobID), Fails: true,
			Holds: []string{movedAccount, noFurther, keptService, "1 of 2 backup deletes were not sent", "1 sent delete did not complete"}},
		{Name: "switched back: after a follow that failed on a finished job", Kind: ClusterDeleteKind, SwitchBack: true, LostWorkItems: true,
			SwitchAt: "GET /jobs/" + DeleteJobID + "/workitems",
			Requests: sequence(sentCluster, postClusterOwner, followed(DeleteJobID)), Fails: true, Lacks: []string{keptCluster},
			Holds: []string{movedAccount, noFurther, keptService, "1 of 2 backup deletes were not sent"}},
		{Name: "account: during the follow of the last delete by owner", Kind: ClusterDeleteKind,
			SwitchAt: "GET /jobs/" + SecondJobID,
			Requests: sequence(sentCluster, postClusterOwner, followed(DeleteJobID), read("del-1"), postServiceOwner, followed(SecondJobID)),
			Lacks:    []string{noFurther}, Holds: []string{movedAccount, "the deletion was not read"}},

		// No report holds a credential of an API address.
		{Name: "URL credentials: address changed during the cluster delete", Kind: ClusterDeleteKind, ToOtherAPI: true,
			URLCredentials: true, SwitchAt: switchOnCluster, Requests: sequence(sentCluster), Fails: true, Lacks: urlCredentials,
			Holds: []string{movedAddress + loopback, "The confirmation was for account " + AccountID + " at " + loopback,
				switchBack + " at API address " + loopback, noFurther, keptService}},
		{Name: "URL credentials: address changed before the first poll of a service delete", Kind: ServiceDeleteKind, ToOtherAPI: true,
			URLCredentials: true, SwitchAt: switchOnService, Requests: sequence(sentService), Fails: true, Lacks: urlCredentials,
			Holds: []string{movedAddress + loopback, "The confirmation was for account " + AccountID + " at " + loopback,
				"did not follow delete job " + ServiceJobID, switchBack + " at API address " + loopback}},
		{Name: "URL credentials: address changed before the first poll of a backup delete", Kind: BackupDeleteKind, ToOtherAPI: true,
			URLCredentials: true, SwitchAt: "POST " + DeletePath, Requests: sequence(postDirect), Fails: true, Lacks: urlCredentials,
			Holds: []string{movedAddress + loopback, "was sent to account " + AccountID, switchBack + " at API address " + loopback}},
		{Name: "URL credentials: account and address changed", Kind: ClusterDeleteKind, AndAPI: true,
			URLCredentials: true, SwitchAt: switchOnCluster, Requests: sequence(sentCluster), Fails: true, Lacks: urlCredentials,
			Holds: []string{movedAccount, "The saved API address changed too. The confirmed request went to " + loopback,
				switchBack + " at API address " + loopback}},
		{Name: "URL credentials: only the credential changed", Kind: ClusterDeleteKind, OnlyCredential: true,
			URLCredentials: true, SwitchAt: switchOnCluster, Requests: sequence(sentCluster), Fails: true, Lacks: urlCredentials,
			Holds: []string{movedAddress + loopback, "differ in a part that is not shown", noFurther}},

		{Name: "API address: during the cluster delete", Kind: ClusterDeleteKind, ToOtherAPI: true, SwitchAt: switchOnCluster,
			Requests: sequence(sentCluster), Fails: true, Lacks: []string{offered},
			Holds: []string{movedAddress, noFurther, keptCluster, keptService}},
		{Name: "API address: during the service delete, before the first poll", Kind: ServiceDeleteKind, ToOtherAPI: true,
			SwitchAt: switchOnService, Requests: sequence(sentService), Fails: true,
			Holds: []string{movedAddress, "did not follow delete job " + ServiceJobID, "No delete of backup files was sent."}},
		{Name: "API address: between two deletes by owner", Kind: ClusterDeleteKind, ToOtherAPI: true, SwitchAt: firstRead,
			Requests: sequence(sentCluster, postClusterOwner, followed(DeleteJobID), read("del-1")), Fails: true,
			Holds: []string{movedAddress, noFurther, keptService}},
	}
}

// SignInRun is one prepared scenario.
type SignInRun struct {
	// Conductor is the API of the confirmed call, and Other the API that a second shell can
	// switch to.
	Conductor, Other *Conductor
	// switchBack saves the confirmed sign-in again.
	switchBack func()
}

// Report returns the writer for the report of the run: w, behind the second shell of a
// scenario that switches back.
func (r SignInRun) Report(s Scenario, w io.Writer) io.Writer {
	if !s.SwitchBack {
		return w
	}
	return &switchingBack{w: w, switchBack: r.switchBack}
}

type switchingBack struct {
	w          io.Writer
	switchBack func()
	done       bool
}

func (s *switchingBack) Write(p []byte) (int, error) {
	if !s.done && bytes.Contains(p, []byte("The saved account changed to")) {
		s.done = true
		s.switchBack()
	}
	return s.w.Write(p)
}

// Prepare starts the fakes of a scenario, signs the test in and arms the change of the saved
// sign-in.
func (s Scenario) Prepare(t *testing.T) SignInRun {
	t.Helper()
	other := New(t)
	c := New(t)
	home := c.SetupSwitchableHome(t)
	if s.URLCredentials {
		c.URL, other.URL = withCredential(c.URL, "confirmed"), withCredential(other.URL, "current")
		SaveSignIn(t, home, AccountID, c.URL)
	}
	if s.EnvAccount {
		t.Setenv("RUNOS_ACCOUNT_ID", AccountID)
	}

	first := Finished("del-1", Deleted(KeyOne))
	if s.TwoPages {
		first.NextCursor = "p2"
		rest := first
		rest.Results, rest.NextCursor = []Result{Deleted(KeyTwo)}, ""
		c.DeletionPage(t, "p2", rest)
	}
	second := Finished("del-2", Deleted(KeyThree))
	switch s.Kind {
	case ClusterDeleteKind:
		c.On(http.MethodDelete, clusterDeletePath, http.StatusOK, BackupOwnersResult(t, true, nil, ClusterOwner(), ServiceOwner()))
		c.Accept("del-1", DeleteJobID)
		c.Accept("del-2", SecondJobID)
		if s.LostWorkItems {
			c.On(http.MethodGet, "/jobs/"+DeleteJobID+"/workitems", http.StatusInternalServerError, `{"error":"unavailable"}`)
		}
		if !s.LostDeleteJob {
			c.DeletionJob(t, DeleteJobID, "completed", first)
		}
		c.DeletionJob(t, SecondJobID, "completed", second)
	case ServiceDeleteKind:
		c.On(http.MethodDelete, serviceDeletePath, http.StatusOK, `{"jobId":"`+ServiceJobID+`"}`)
		if !s.LostJob {
			c.Job(ServiceJobID, "completed", BackupOwnersResult(t, false, nil, ServiceOwner()))
		}
		c.Accept("del-2", SecondJobID)
		c.DeletionJob(t, SecondJobID, "completed", second)
	case BackupDeleteKind:
		c.Accept("del-1", DeleteJobID)
		c.DeletionJob(t, DeleteJobID, "completed", first)
	}

	if s.SwitchAt != "" {
		method, path, _ := strings.Cut(s.SwitchAt, " ")
		account, apiURL := OtherAccountID, c.URL
		switch {
		case s.ToOtherAPI:
			account, apiURL = AccountID, other.URL
		case s.AndAPI:
			apiURL = other.URL
		case s.OnlyCredential:
			account, apiURL = AccountID, c.URL+"?token=current-secret"
		}
		c.When(method, path, func() { SaveSignIn(t, home, account, apiURL) })
	}
	confirmedURL := c.URL
	return SignInRun{Conductor: c, Other: other, switchBack: func() { SaveSignIn(t, home, AccountID, confirmedURL) }}
}

// Check judges a finished run. text is the whole report together with the error, and failed
// says whether the surface reported a failure.
func (s Scenario) Check(t *testing.T, run SignInRun, text string, failed bool) {
	t.Helper()
	if got := run.Conductor.Lines(); !slices.Equal(got, s.Requests) {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(s.Requests, "\n"))
	}
	if got := run.Other.Lines(); len(got) != 0 {
		t.Errorf("the other API received %v", got)
	}
	if failed != s.Fails {
		t.Errorf("failed = %v, want %v:\n%s", failed, s.Fails, text)
	}
	for _, wanted := range s.Holds {
		if !strings.Contains(text, wanted) {
			t.Errorf("the report lacks %q:\n%s", wanted, text)
		}
	}
	for _, unwanted := range s.Lacks {
		if strings.Contains(text, unwanted) {
			t.Errorf("the report must not hold %q:\n%s", unwanted, text)
		}
	}
}
