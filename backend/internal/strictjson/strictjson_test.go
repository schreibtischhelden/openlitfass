package strictjson

import (
	"encoding/json"
	"reflect"
	"testing"
)

type inner struct {
	Path string `json:"path"`
}

type base struct {
	ID string `json:"id"`
}

type sample struct {
	base
	Name    string            `json:"name,omitempty"`
	Skipped string            `json:"-"`
	Inner   *inner            `json:"inner"`
	List    []inner           `json:"list"`
	ByKey   map[string]inner  `json:"byKey"`
	Raw     json.RawMessage   `json:"raw"`
	Any     any               `json:"any"`
	Plain   map[string]string `json:"plain"`
}

func TestUnknown(t *testing.T) {
	tests := []struct {
		name string
		json string
		want []string
	}{
		{"known fields", `{"id":"1","name":"n","inner":{"path":"p"},"list":[{"path":"a"}],"byKey":{"k":{"path":"b"}}}`, nil},
		{"case-insensitive like encoding/json", `{"NAME":"n"}`, nil},
		{"top level", `{"nme":"n"}`, []string{"nme"}},
		{"embedded struct field is known", `{"id":"1"}`, nil},
		{"ignored field is unknown", `{"Skipped":"x"}`, []string{"Skipped"}},
		{"nested object", `{"inner":{"paht":"p"}}`, []string{"inner.paht"}},
		{"slice element", `{"list":[{"path":"a"},{"x":1}]}`, []string{"list[1].x"}},
		{"map value", `{"byKey":{"k":{"y":1}}}`, []string{"byKey.k.y"}},
		{"map keys are free", `{"plain":{"anything":"x"}}`, nil},
		{"raw and any are free", `{"raw":{"a":[{"b":1}]},"any":{"c":1}}`, nil},
		{"several, sorted", `{"b":1,"a":2}`, []string{"a", "b"}},
		{"not an object where a struct is expected", `{"inner":"text"}`, nil},
		{"invalid json", `{"a":`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Unknown([]byte(tt.json), &sample{})
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Unknown() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCheckMessage(t *testing.T) {
	err := Check([]byte(`{"auth_env":"x"}`), &sample{})
	if err == nil || err.Error() != `unknown field "auth_env"` {
		t.Errorf("one field: %v", err)
	}
	err = Check([]byte(`{"a":1,"inner":{"b":2}}`), &sample{})
	if err == nil || err.Error() != `unknown fields "a", "inner.b"` {
		t.Errorf("two fields: %v", err)
	}
	if err := Check([]byte(`{"name":"n"}`), &sample{}); err != nil {
		t.Errorf("known: %v", err)
	}
}
