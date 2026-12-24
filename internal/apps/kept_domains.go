package apps

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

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
	// EmptyListToo leaves out the domains that an empty list removes too. For
	// `runos deploy` only: its domain question names them and asks.
	EmptyListToo bool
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
		if len(port.Domains) == 0 || !(unsaid || empty && k.EmptyListToo) {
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

// additiveOnly is SectionDiff.AdditiveOnly for the deploy gate, where an empty
// list of domains and no list are the same when the server has no domain left
// there. Otherwise the list would be a local edit, and with the zero defaults
// that only the server has, each deploy of such a yaml would need --force.
func (k KeptDomains) additiveOnly(yamlPath string, server *PulledApp) bool {
	if k.Yaml == nil || !k.EmptyListToo || !k.ServerKeeps() {
		return false
	}
	localBytes, err := os.ReadFile(yamlPath)
	if err != nil {
		return false
	}
	serverBytes, err := yaml.Marshal(server)
	if err != nil {
		return false
	}
	var localMap, serverMap map[string]any
	if yaml.Unmarshal(localBytes, &localMap) != nil || yaml.Unmarshal(serverBytes, &serverMap) != nil {
		return false
	}
	dropEmptyList(localMap, "domain")
	ports, _ := localMap["servicePortMappings"].([]any)
	for _, p := range ports {
		if port, ok := p.(map[string]any); ok {
			dropEmptyList(port, "domains")
		}
	}
	return mapIsSubset(localMap, serverMap)
}

func dropEmptyList(m map[string]any, key string) {
	if list, ok := m[key].([]any); ok && len(list) == 0 {
		delete(m, key)
	}
}

// stayingDomainsNotes names the domains that a deploy keeps.
func stayingDomainsNotes(stays []string) []string {
	if len(stays) == 0 {
		return nil
	}
	return []string{"custom domains that stay, not in runos.yaml: " + strings.Join(stays, ", ") + ". A deploy keeps them."}
}
