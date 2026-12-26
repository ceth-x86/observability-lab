package architecture

import (
	"strings"
	"testing"
)

const valid = `name: demo
components:
  - {id: ui, kind: frontend, version: v1, instances: 1}
  - {id: db, kind: database, version: v2, instances: 2}
states:
  - {id: data, owner: db, description: timeseries, persistence: disk, copies: 2, replication: synchronous}
queues:
  - {id: buffer, owner: ui, capacity: 100 events, persistence: memory, overflow: drop}
connections:
  - {from: ui, to: db, kind: query, protocol: HTTP}
  - {from: ui, to: db, kind: query, protocol: HTTP}
  - {from: ui, to: buffer, kind: telemetry, protocol: in-process}
`

func TestParseAndRender(t *testing.T) {
	s, err := Parse(strings.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Mermaid()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"flowchart LR", "direct query fan-out=1", "copies=2", "replication=synchronous", "capacity=100 events", "owns", "query: HTTP"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	again, _ := s.Mermaid()
	if got != again {
		t.Fatal("nondeterministic output")
	}
}

func TestRejectInvalidStack(t *testing.T) {
	for name, input := range map[string]string{
		"empty":                      "",
		"unknown field":              valid + "typo: true\n",
		"multiple documents":         valid + "---\nname: extra\n",
		"duplicate":                  strings.Replace(valid, "id: db", "id: ui", 1),
		"unknown endpoint":           strings.Replace(valid, "to: db", "to: missing", 1),
		"unknown owner":              strings.Replace(valid, "owner: db", "owner: missing", 1),
		"negative instances":         strings.Replace(valid, "instances: 2", "instances: -1", 1),
		"no replication declaration": strings.Replace(valid, "replication: synchronous", "replication: ''", 1),
		"unknown kind":               strings.Replace(valid, "kind: query", "kind: typo", 1),
		"bad yaml":                   "name: [",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(input)); err == nil {
				t.Fatal("accepted invalid stack")
			}
		})
	}
}

func TestMermaidEscapesUntrustedLabels(t *testing.T) {
	s := Stack{Name: "test", Components: []Component{{ID: "end\"] --> evil[\"<script>", Kind: "a|b", Version: "#quot;", Instances: 1}}}
	got, err := s.Mermaid()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "<script>") || strings.Contains(got, `end\"] -->`) || !strings.Contains(got, "#34;") || !strings.Contains(got, "#124;") {
		t.Fatal(got)
	}
}
