package mcp

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestMCPSharedQuerySchema(t *testing.T) {
	for _, name := range []string{"inspect", "wait_for"} {
		def := testDefinitionByName(t, name)
		var schema struct {
			Properties struct {
				Target struct {
					Properties struct {
						Match struct {
							Type        string
							Enum        []string
							Description string
						}
					}
				}
				Until struct{ Enum []string }
			}
		}
		if err := json.Unmarshal(def.schema, &schema); err != nil {
			t.Fatal(err)
		}
		mode := schema.Properties.Target.Properties.Match
		if mode.Type != "string" || !reflect.DeepEqual(mode.Enum, []string{"contains", "exact", "regex"}) {
			t.Errorf("%s match schema = %+v", name, mode)
		}
		requireTestContains(t, mode.Description, "RE2")
		requireTestContains(t, mode.Description, "case-insensitive")
		if name == "wait_for" && !reflect.DeepEqual(schema.Properties.Until.Enum, []string{"exists", "absent", "unique"}) {
			t.Errorf("until enum = %v", schema.Properties.Until.Enum)
		}
	}
}

func TestMCPSharedQueryPassthrough(t *testing.T) {
	for _, name := range []string{"inspect", "wait_for"} {
		t.Run(name, func(t *testing.T) {
			fake := newTestDeviceService(t)
			session := connectTestInMemory(t, newTestMCPServer(t, fake))
			args := map[string]any{
				"reference": "O1",
				"target":    map[string]any{"text": `第\d+页`, "match": "regex", "role": "input", "action": "text"},
				"state":     map[string]any{"value": "", "enabled": true, "focused": false, "checked": false, "selected": false},
			}
			if name == "wait_for" {
				args["timeout_s"], args["until"], args["stable"], args["image"], args["full"] = 2, "unique", true, true, true
			}
			_ = callTestTool(t, session, name, args)
			requests := fake.requestsFor(name)
			if len(requests) != 1 || (requests[0].OperationID == "") != (name == "inspect") {
				t.Fatalf("%s requests = %+v", name, requests)
			}
			want, err := json.Marshal(args)
			if err != nil || !sameResultJSON([]byte(requests[0].Body), want) {
				t.Fatalf("%s changed selectors: got %s, want %s", name, requests[0].Body, want)
			}
		})
	}
}
