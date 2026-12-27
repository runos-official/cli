package deploy

import "testing"

func TestListsWithAnEntryWithoutAValue(t *testing.T) {
	const ports = "app: a\nservicePortMappings:\n  - port: 80\n"
	for _, tc := range []struct {
		yaml         string
		domain, tags bool
	}{
		{ports, false, false},
		{ports + "domain: a.example.com\n", false, false},
		{ports + "domain: [a.example.com, '*.b.example.com', c_d.example.com.]\n", false, false},
		{ports + "domain: ''\n", true, false},
		{ports + "domain:\n", false, false}, // says nothing
		{ports + "domain: []\n", false, false},
		{ports + "domain: [a.example.com, ]\n", true, false},
		{ports + "domain: [a.example.com, # more to come\n  ]\n", false, false},
		{ports + "domain: [\n  a.example.com,\n]\n", false, false},
		{ports + "domain: [\n  a.example.com,\n  \n]\n", true, false},
		{ports + "domain: ['a.example.com, ]', b.example.com]\n", false, false},
		{ports + "domain: [\"a.example.com\"]\n", false, false},
		{ports + "domain: www..example.com\n", true, false},
		{ports + "domain: www.\n", true, false},
		{ports + "domain: app-.example.com\n", true, false},
		{ports + "domain: a.example.com,\n", true, false},
		{ports + "domain: ${NAME}\n", true, false},
		{ports + "    domains: [{fqdn: a.example.com}]\n", false, false},
		{ports + "    domains: [{fqdn: a.example.com}, ]\n", true, false},
		{ports + "    domains:\n      - fqdn:\n", true, false},
		{ports + "    domains:\n      - fqdn: a.example.com\n      -\n", true, false},
		{ports + "nodeAffinityTags: [gpu, 'disk:ssd', arm]\n", false, false},
		{ports + "nodeAffinityTags: [gpu, disk:ssd]\n", false, false},
		{ports + "nodeAffinityTags: [gpu, ~]\n", false, true},
		{ports + "nodeAffinityTags: [gpu, 'disk:']\n", false, true},
		{ports + "nodeAffinityTags: [gpu, ':ssd']\n", false, true},
		{ports + "nodeAffinityTags: [größe,]\n", false, true},
		{ports + "x-list: &l [gpu, ]\nnodeAffinityTags: *l\n", false, true},
	} {
		c := &DeployConfig{}
		c.findListsWithoutValue([]byte(tc.yaml))
		if c.DomainWithoutValue() != tc.domain || c.NodeTagWithoutValue() != tc.tags {
			t.Errorf("domain = %v, tags = %v for\n%s", c.DomainWithoutValue(), c.NodeTagWithoutValue(), tc.yaml)
		}
	}
}
