package backupfixture

import (
	"fmt"
	"net/http"
	"testing"
)

// Keys and sentences that the fixtures share. The sentences come from the reason code table
// of the contract.
const (
	KeyOne   = "runos-backups/etcd-abc123/etcd_snapshot_2026_01_01T00_00_00Z.db.gz"
	KeyTwo   = "runos-backups/etcd-abc123/etcd_snapshot_2026_01_02T00_00_00Z.db.gz"
	KeyThree = "moco/mysql-cd456/mysql-cd456/20260103-000000/dump.tar"

	DeniedReason      = "The object store refused access to the key of this integration."
	InterruptedReason = "The delete job ended before it handled all files."
	RunningReason     = "An earlier delete of the backup files of this owner in this integration is still running."
)

// Result is one file result of a deletion read.
type Result struct {
	Key        string `json:"key"`
	Outcome    string `json:"outcome"`
	ReasonCode string `json:"reasonCode,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// Deleted is the result of a file that the store deleted.
func Deleted(key string) Result { return Result{Key: key, Outcome: "deleted"} }

// Refused is the result of a file that the store refused to delete.
func Refused(key string) Result {
	return Result{Key: key, Outcome: "refused", ReasonCode: "store_access_denied", Reason: DeniedReason}
}

// Deletion is the answer of the deletion read.
type Deletion struct {
	DeletionID    string   `json:"deletionId"`
	IntegrationID string   `json:"integrationId"`
	Trigger       string   `json:"trigger"`
	Owner         Owner    `json:"owner"`
	State         string   `json:"state"`
	Complete      bool     `json:"complete"`
	Deleted       int      `json:"deleted"`
	Refused       int      `json:"refused"`
	Failed        int      `json:"failed"`
	Skipped       int      `json:"skipped"`
	ReasonCode    string   `json:"reasonCode,omitempty"`
	Reason        string   `json:"reason,omitempty"`
	Results       []Result `json:"results"`
	NextCursor    string   `json:"nextCursor,omitempty"`
}

// Owner names a backup owner in a deletion read and in a backupOwners list.
type Owner struct {
	IntegrationID string `json:"integrationId,omitempty"`
	OwnerKind     string `json:"ownerKind"`
	OwnerID       string `json:"ownerId"`
	OwnerName     string `json:"ownerName,omitempty"`
	Kind          string `json:"kind,omitempty"`
}

// ClusterOwner is the etcd entry of a backupOwners list.
func ClusterOwner() Owner {
	return Owner{IntegrationID: IntegrationID, OwnerKind: "cluster", OwnerID: ClusterID, Kind: "etcd"}
}

// ServiceOwner is the PostgreSQL entry of a backupOwners list.
func ServiceOwner() Owner {
	return Owner{IntegrationID: IntegrationID, OwnerKind: "service", OwnerID: ServiceOSID, Kind: "postgresql"}
}

// Finished builds a finished deletion read. The counts come from the results, and the
// deletion is complete when no result is refused or failed.
func Finished(deletionID string, results ...Result) Deletion {
	d := Deletion{
		DeletionID: deletionID, IntegrationID: IntegrationID, Trigger: "owner",
		Owner: Owner{OwnerKind: "cluster", OwnerID: ClusterID, OwnerName: "demo"},
		State: "finished", Results: results,
	}
	for _, r := range results {
		switch r.Outcome {
		case "deleted":
			d.Deleted++
		case "refused":
			d.Refused++
		default:
			d.Failed++
		}
	}
	d.Complete = d.Refused == 0 && d.Failed == 0
	return d
}

// DeletionJob serves a delete job in a final state, with the locator in its result, and the
// read of its deletion. The job result holds no key, as the contract demands.
func (c *Conductor) DeletionJob(t *testing.T, jobID, status string, d Deletion) {
	t.Helper()
	c.Job(jobID, status, fmt.Sprintf(
		`{"backupDelete":{"deletionId":%q,"integrationId":%q,"complete":%t,"deleted":%d,"refused":%d,"failed":%d,"skipped":%d}}`,
		d.DeletionID, d.IntegrationID, d.Complete, d.Deleted, d.Refused, d.Failed, d.Skipped))
	c.On(http.MethodGet, DeletionPath(d.DeletionID), http.StatusOK, encode(t, d))
}

// DeletionPage serves one more page of a deletion read.
func (c *Conductor) DeletionPage(t *testing.T, cursor string, d Deletion) {
	t.Helper()
	c.On(http.MethodGet, DeletionPath(d.DeletionID)+"?cursor="+cursor, http.StatusOK, encode(t, d))
}

// Accept queues the 202 answer of one delete request.
func (c *Conductor) Accept(deletionID, jobID string) {
	c.On(http.MethodPost, DeletePath, http.StatusAccepted, fmt.Sprintf(`{"deletionId":%q,"jobId":%q}`, deletionID, jobID))
}

// RefuseDelete queues a refused delete request.
func (c *Conductor) RefuseDelete(reasonCode, reason string) {
	c.On(http.MethodPost, DeletePath, http.StatusConflict,
		fmt.Sprintf(`{"error":%q,"code":"backup_files.refused","reasonCode":%q,"reason":%q}`, reason, reasonCode, reason))
}

// BackupOwnersResult is the JSON of a backupOwners list with its notManaged names. With
// clusterDeleted it is the 200 answer of a cluster delete, else a service delete job result.
func BackupOwnersResult(t *testing.T, clusterDeleted bool, notManaged []string, owners ...Owner) string {
	t.Helper()
	if owners == nil {
		owners = []Owner{}
	}
	body := map[string]any{"backupOwners": owners, "notManaged": notManaged}
	if clusterDeleted {
		body["clusterDeleted"] = true
	}
	return encode(t, body)
}
