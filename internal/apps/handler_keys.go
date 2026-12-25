package apps

import "maps"

// handlerKeys are the config keys that RunOS writes itself when it links a
// service to an app, per service type. The Umami link pins its website with
// them. A runos.yaml that does not name them keeps them on each deploy and
// sync, so they are no drift. The API holds the same list.
var handlerKeys = map[string][]string{
	"umami": {"websiteId", "websiteDomain"},
}

// withoutHandlerKeys is server without the handler keys that local does not
// name. A key that local names is still compared. It changes neither map.
func withoutHandlerKeys(server, local map[string]ServiceRequirement) map[string]ServiceRequirement {
	out := maps.Clone(server)
	for alias, srv := range server {
		loc, linked := local[alias]
		if !linked || loc.Type != srv.Type || loc.ID != srv.ID {
			continue
		}
		config := maps.Clone(srv.Config)
		for _, key := range handlerKeys[srv.Type] {
			if _, named := loc.Config[key]; !named {
				delete(config, key)
			}
		}
		srv.Config = config
		out[alias] = srv
	}
	return out
}
