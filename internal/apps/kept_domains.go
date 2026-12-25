package apps

import (
	"fmt"
	"maps"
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
	// not in the list of the yaml (FCR 4107). For that command only, which also
	// passes what the server chose for an app that never ran (leaveOutChosen).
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

// leaveOutChosen takes the resources and the cluster domain that the server
// chose for a new app out of server, and returns the ones that runos.yaml does
// not state. Only for `runos deploy`, and only while nothing of the app runs:
// its first upload or its builds failed, so the CLI did not write them into
// runos.yaml yet. That deploy changes none of them, because the server keeps
// what the yaml does not state. A value that the yaml states differently leaves
// all of them in, and so does a list of archives that cannot be read.
func (k KeptDomains) leaveOutChosen(server *PulledApp, raw map[string]any, archives func() ([]CliArchive, error)) (stay []string) {
	if k.Yaml == nil || !k.DeployAsks || stringOr(raw, "deployType") != "cli" {
		return nil
	}
	class, chosen := k.Yaml.ResourceRequirementClassID, server.ResourceRequirementClassID
	domainChosen := k.Yaml.ClusterDomainID == "" && server.ClusterDomainID != ""
	if class == chosen && !domainChosen {
		return nil
	}
	stated := map[string]int{
		"cpuRequestMc": k.Yaml.CPURequestMc, "cpuLimitMc": k.Yaml.CPULimitMc,
		"memoryRequestMb": k.Yaml.MemoryRequestMb, "memoryLimitMb": k.Yaml.MemoryLimitMb,
	}
	maps.DeleteFunc(stated, func(_ string, v int) bool { return v == 0 })
	if k.Yaml.Replicas != nil {
		stated["replicas"] = *k.Yaml.Replicas
	}
	for name, v := range stated {
		if has, ok := asInt(raw[name]); !ok || has != v {
			return nil
		}
	}
	// The server calls a class with another value beside it "custom".
	if class != "" && class != chosen && (chosen != "custom" || len(stated) == 0) {
		return nil
	}
	if found, err := archives(); err != nil || slices.ContainsFunc(found, func(a CliArchive) bool { return a.BuildStatus != "failed" }) {
		return nil
	}

	if class == "" && chosen != "" {
		stay = append(stay, "resourceRequirementClassId "+chosen)
	}
	if chosen == "custom" { // no class says what these are
		for _, name := range []string{"replicas", "cpuRequestMc", "cpuLimitMc", "memoryRequestMb", "memoryLimitMb"} {
			has, ok := asInt(raw[name])
			if _, said := stated[name]; ok && !said {
				stay = append(stay, fmt.Sprintf("%s %d", name, has))
			}
		}
	}
	server.ResourceRequirementClassID = class
	value := func(name string) *int {
		v, ok := stated[name]
		if !ok {
			return nil
		}
		return &v
	}
	server.CPURequestMc, server.CPULimitMc = value("cpuRequestMc"), value("cpuLimitMc")
	server.MemoryRequestMb, server.MemoryLimitMb = value("memoryRequestMb"), value("memoryLimitMb")
	server.Replicas = stated["replicas"]
	if domainChosen {
		stay = append(stay, "clusterDomainId "+server.ClusterDomainID)
		server.ClusterDomainID = ""
	}
	return stay
}

// chosenNotes names what the server chose for a new app.
func chosenNotes(stay []string) []string {
	if len(stay) == 0 {
		return nil
	}
	return []string{"chosen by the server, not in runos.yaml: " + strings.Join(stay, ", ") + ". This deploy keeps it."}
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
