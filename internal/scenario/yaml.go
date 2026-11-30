package scenario

import (
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type yamlScenario struct {
	Version      int                   `yaml:"version"`
	Name         string                `yaml:"name"`
	Description  string                `yaml:"description"`
	Defaults     *yamlDefaults         `yaml:"defaults"`
	Variables    map[string]string     `yaml:"variables"`
	Flows        []*yamlFlow           `yaml:"flows"`
	Connections  []*yamlConnection     `yaml:"connections"`
	Endpoints    []*yamlEndpoint       `yaml:"endpoints"`
	Transactions []*yamlTransactionDef `yaml:"transactions"`
	Thresholds   []*yamlThreshold      `yaml:"thresholds"`
	Datasets     []*yamlDataset        `yaml:"datasets"`
}

type yamlDefaults struct {
	BaseURL   string            `yaml:"base_url"`
	TimeoutMS int               `yaml:"timeout_ms"`
	Headers   map[string]string `yaml:"headers"`
}

type yamlFlow struct {
	Name            string      `yaml:"name"`
	Weight          int         `yaml:"weight"`
	WaitMS          *yamlWait   `yaml:"wait_ms"`
	ContinueOnError bool        `yaml:"continue_on_error"`
	Steps           []*yamlStep `yaml:"steps"`
}

type yamlWait struct {
	MinMS int `yaml:"min_ms"`
	MaxMS int `yaml:"max_ms"`
}

type yamlStep struct {
	Line        int              `yaml:"-"`
	Request     *yamlRequest     `yaml:"-"`
	Transaction *yamlTransaction `yaml:"-"`
	Sleep       *yamlSleep       `yaml:"-"`
	Set         *yamlSet         `yaml:"-"`
	Endpoint    string           `yaml:"-"`
	hasEndpoint bool
}

func (s *yamlStep) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: step must be a mapping", node.Line)
	}
	s.Line = node.Line
	n := 0
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		switch key {
		case "request":
			s.Request = &yamlRequest{}
			if err := val.Decode(s.Request); err != nil {
				return err
			}
			n++
		case "transaction":
			s.Transaction = &yamlTransaction{}
			if err := val.Decode(s.Transaction); err != nil {
				return err
			}
			n++
		case "sleep":
			s.Sleep = &yamlSleep{}
			if err := val.Decode(s.Sleep); err != nil {
				return err
			}
			n++
		case "set":
			s.Set = &yamlSet{}
			if err := val.Decode(s.Set); err != nil {
				return err
			}
			n++
		case "endpoint":
			if err := val.Decode(&s.Endpoint); err != nil {
				return fmt.Errorf("line %d: endpoint must be a string", node.Content[i].Line)
			}
			s.hasEndpoint = true
			n++
		default:
			return fmt.Errorf("line %d: unknown step field %q", node.Content[i].Line, key)
		}
	}
	if n != 1 {
		return fmt.Errorf("line %d: step must contain exactly one of request/transaction/sleep/set/endpoint", node.Line)
	}
	return nil
}

type yamlRequest struct {
	Name            string                  `yaml:"name"`
	Group           string                  `yaml:"group"`
	Method          string                  `yaml:"method"`
	Path            string                  `yaml:"path"`
	Headers         map[string]string       `yaml:"headers"`
	Body            string                  `yaml:"body"`
	Expect          *yamlExpect             `yaml:"expect"`
	Extract         map[string]*yamlExtract `yaml:"extract"`
	TimeoutMS       int                     `yaml:"timeout_ms"`
	ContinueOnError bool                    `yaml:"continue_on_error"`
}

type yamlExpect struct {
	Status       intList        `yaml:"status"`
	BodyContains string         `yaml:"body_contains"`
	JSON         map[string]any `yaml:"json"`
}

type yamlExtract struct {
	JSON     string `yaml:"json"`
	Header   string `yaml:"header"`
	Regex    string `yaml:"regex"`
	Group    int    `yaml:"group"`
	Required *bool  `yaml:"required"`
}

type yamlTransaction struct {
	Name            string      `yaml:"name"`
	Group           string      `yaml:"group"`
	ContinueOnError bool        `yaml:"continue_on_error"`
	Steps           []*yamlStep `yaml:"steps"`
}

type yamlSleep struct {
	MinMS int `yaml:"min_ms"`
	MaxMS int `yaml:"max_ms"`
}

type yamlSet struct {
	Name  string `yaml:"name"`
	Value string `yaml:"value"`
}

type intList []int

func (l *intList) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		var v int
		if err := node.Decode(&v); err != nil {
			return fmt.Errorf("line %d: status must be an integer or list of integers", node.Line)
		}
		*l = intList{v}
		return nil
	case yaml.SequenceNode:
		var vs []int
		if err := node.Decode(&vs); err != nil {
			return fmt.Errorf("line %d: status list must contain integers", node.Line)
		}
		*l = intList(vs)
		return nil
	default:
		return fmt.Errorf("line %d: status must be an integer or list of integers", node.Line)
	}
}

func anyToString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}
