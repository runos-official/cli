package apps

import (
	"fmt"
	"slices"
	"strings"

	"github.com/runos-official/cli/internal/deploy"
)

// KeptDomains says which custom domains of the server are not drift, although
// runos.yaml does not list them (FCR 4036). The zero value keeps today's strict
// reading: each of them is drift. A name that is missing in a list of names is
// always drift, and so is a port that the yaml does not have.
type KeptDomains struct {
	// Yaml is runos.yaml as the deploy sends it.
	Yaml *deploy.DeployConfig
	// ServerKeeps reports whether the server says that a deploy keeps the
	// domains that runos.yaml says nothing about. It is asked only when there is
	// such a domain, or one that an empty list removes.
	ServerKeeps func() bool
	// ServerKeepsTags is the same for the node tags of an app whose yaml has no
	// line for them (FCR 4108).
	ServerKeepsTags func() bool
	// DeployAsks leaves out also what `runos deploy` names in a question of its
	// own: the domains that an empty list removes, and the node tags that are
	// not in the list of the yaml (FCR 4107). For that command only.
	DeployAsks bool
}

// leaveOut takes these domains out of server and returns the ones that a
// deploy keeps.
func (k KeptDomains) leaveOut(server *PulledApp) (stays []string) {
	if k.Yaml == nil {
		return nil
	}
	asked := false
	for i := range server.ServicePortMappings {
		port := &server.ServicePortMappings[i]
		unsaid, empty := k.Yaml.NoDomainsAt(port.Port)
		if len(port.Domains) == 0 || !(unsaid || empty && k.DeployAsks) {
			continue
		}
		if !asked && !k.ServerKeeps() {
			return nil
		}
		asked = true
		if unsaid {
			for _, d := range port.Domains {
				stays = append(stays, fmt.Sprintf("%s (port %d)", d.Fqdn, port.Port))
			}
		}
		port.Domains = nil
	}
	return stays
}

// leaveOutTags takes the node tags that are no drift out of server: the ones
// that a deploy keeps because the yaml has no line for them, which it returns,
// and for `runos deploy` the ones that the yaml's list does not have.
func (k KeptDomains) leaveOutTags(server *PulledApp) (stay []string) {
	if k.Yaml == nil || len(server.NodeAffinityTags) == 0 {
		return nil
	}
	if k.Yaml.NodeAffinityTags == nil {
		if k.ServerKeepsTags() {
			stay, server.NodeAffinityTags = server.NodeAffinityTags, nil
		}
		return stay
	}
	if k.DeployAsks {
		gone := k.Yaml.NodeTagsThatGo(server.NodeAffinityTags)
		server.NodeAffinityTags = slices.DeleteFunc(slices.Clone(server.NodeAffinityTags), func(tag string) bool {
			return slices.Contains(gone, tag)
		})
	}
	return nil
}

// stayingTagsNotes names the node tags that a deploy keeps.
func stayingTagsNotes(stay []string) []string {
	if len(stay) == 0 {
		return nil
	}
	return []string{"node tags that stay, not in runos.yaml: " + strings.Join(stay, ", ") + ". A deploy keeps them; runos apps sync removes them."}
}

// stayingDomainsNotes names the domains that a deploy keeps.
func stayingDomainsNotes(stays []string) []string {
	if len(stays) == 0 {
		return nil
	}
	return []string{"custom domains that stay, not in runos.yaml: " + strings.Join(stays, ", ") + ". A deploy keeps them."}
}
