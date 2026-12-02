package architecture

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Stack struct {
	Name        string       `yaml:"name"`
	Components  []Component  `yaml:"components"`
	States      []State      `yaml:"states"`
	Queues      []Queue      `yaml:"queues"`
	Connections []Connection `yaml:"connections"`
}

type Component struct {
	ID        string `yaml:"id"`
	Kind      string `yaml:"kind"`
	Version   string `yaml:"version"`
	Instances int    `yaml:"instances"`
}

type State struct {
	ID          string `yaml:"id"`
	Owner       string `yaml:"owner"`
	Description string `yaml:"description"`
	Persistence string `yaml:"persistence"`
	Copies      int    `yaml:"copies"`
	Replication string `yaml:"replication"`
}

type Queue struct {
	ID          string `yaml:"id"`
	Owner       string `yaml:"owner"`
	Capacity    string `yaml:"capacity"`
	Persistence string `yaml:"persistence"`
	Overflow    string `yaml:"overflow"`
}

type Connection struct {
	From        string `yaml:"from"`
	To          string `yaml:"to"`
	Protocol    string `yaml:"protocol"`
	Kind        string `yaml:"kind"`
	Description string `yaml:"description"`
}

func Parse(r io.Reader) (Stack, error) {
	var s Stack
	d := yaml.NewDecoder(r)
	d.KnownFields(true)
	if err := d.Decode(&s); err != nil {
		return s, fmt.Errorf("decode stack: %w", err)
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return s, fmt.Errorf("expected exactly one YAML document")
	}
	return s, s.Validate()
}

func (s Stack) Validate() error {
	if strings.TrimSpace(s.Name) == "" || len(s.Components) == 0 {
		return fmt.Errorf("name and components are required")
	}
	ids := map[string]bool{}
	components := map[string]bool{}
	add := func(id string) error {
		if strings.TrimSpace(id) == "" || ids[id] {
			return fmt.Errorf("empty or duplicate id %q", id)
		}
		ids[id] = true
		return nil
	}
	for _, c := range s.Components {
		if err := add(c.ID); err != nil {
			return err
		}
		components[c.ID] = true
		if c.Instances < 1 || c.Kind == "" || c.Version == "" {
			return fmt.Errorf("component %q requires kind, version and positive instances", c.ID)
		}
	}
	for _, st := range s.States {
		if err := add(st.ID); err != nil {
			return err
		}
		if !components[st.Owner] || st.Description == "" || st.Persistence == "" || st.Copies < 1 || st.Replication == "" {
			return fmt.Errorf("state %q requires a component owner, description, persistence, copies and replication", st.ID)
		}
	}
	for _, q := range s.Queues {
		if err := add(q.ID); err != nil {
			return err
		}
		if !components[q.Owner] || q.Capacity == "" || q.Persistence == "" || q.Overflow == "" {
			return fmt.Errorf("queue %q requires a component owner, capacity, persistence and overflow", q.ID)
		}
	}
	for _, c := range s.Connections {
		if !ids[c.From] || !ids[c.To] || c.Protocol == "" {
			return fmt.Errorf("connection %q -> %q requires known endpoints and protocol", c.From, c.To)
		}
		switch c.Kind {
		case "request", "telemetry", "query", "replication":
		default:
			return fmt.Errorf("unknown connection kind %q", c.Kind)
		}
	}
	return nil
}

func (s Stack) Mermaid() (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	ids := map[string]string{}
	node := func(id string, lines ...string) {
		n := "n" + strconv.Itoa(len(ids))
		ids[id] = n
		for i := range lines {
			lines[i] = escape(lines[i])
		}
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", n, strings.Join(lines, "<br/>"))
	}
	for _, c := range s.Components {
		targets := map[string]bool{}
		for _, edge := range s.Connections {
			if edge.From == c.ID && edge.Kind == "query" {
				targets[edge.To] = true
			}
		}
		node(c.ID, c.ID, c.Kind+" "+c.Version, fmt.Sprintf("instances=%d", c.Instances), fmt.Sprintf("direct query fan-out=%d", len(targets)))
	}
	for _, st := range s.States {
		node(st.ID, "state: "+st.ID, st.Description, st.Persistence, fmt.Sprintf("copies=%d", st.Copies), "replication="+st.Replication)
	}
	for _, q := range s.Queues {
		node(q.ID, "queue: "+q.ID, "capacity="+q.Capacity, q.Persistence, "overflow="+q.Overflow)
	}
	for _, st := range s.States {
		fmt.Fprintf(&b, "  %s -. \"owns\" .-> %s\n", ids[st.Owner], ids[st.ID])
	}
	for _, q := range s.Queues {
		fmt.Fprintf(&b, "  %s -. \"owns\" .-> %s\n", ids[q.Owner], ids[q.ID])
	}
	for _, c := range s.Connections {
		fmt.Fprintf(&b, "  %s -->|\"%s\"| %s\n", ids[c.From], escape(c.Kind+": "+c.Protocol+" "+c.Description), ids[c.To])
	}
	return b.String(), nil
}

func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\n', '\r':
			b.WriteByte(' ')
		case '#', '"', '<', '>', '&', '|', '[', ']', '{', '}', '`', '\\':
			fmt.Fprintf(&b, "#%d;", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
