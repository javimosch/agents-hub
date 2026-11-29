package flow

import "testing"

func TestAValueInAURLStaysWhereItWasPut(t *testing.T) {
	cases := []struct{ name, tmpl, value, want string }{
		{"query value", "http://h/x?item={{v}}", "widget&admin=true", "http://h/x?item=widget%26admin%3Dtrue"},
		{"query space and hash", "http://h/x?q={{v}}", "a b#c", "http://h/x?q=a+b%23c"},
		{"query name", "http://h/x?{{v}}=1", "a=2&b", "http://h/x?a%3D2%26b=1"},
		{"path segment", "http://h/items/{{v}}/info", "a/b?c#d", "http://h/items/a%2Fb%3Fc%23d/info"},
		{"dots inside a name", "http://h/items/{{v}}", "v1..2", "http://h/items/v1..2"},
		{"already encoded stays text", "http://h/items/{{v}}", "%2e%2e", "http://h/items/%252e%252e"},
		{"fragment", "http://h/x#{{v}}", "a b", "http://h/x#a+b"},
		{"host", "http://{{v}}/x", "api.example.com:8443", "http://api.example.com:8443/x"},
		{"a whole base URL", "{{v}}/items", "http://h:1/api", "http://h:1/api/items"},
		{"a whole URL", "{{v}}", "http://h/x?a=1", "http://h/x?a=1"},
		{"a value after a base is still encoded", "{{base}}/items/{{v}}", "../x", "http://h/items/..%2Fx"},
		{"query after a base", "{{base}}?q={{v}}", "a&b", "http://h?q=a%26b"},
		{"dots in a query are data", "http://h/x?p={{v}}", "..", "http://h/x?p=.."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Renderer{Data: map[string]string{"v": c.value, "base": "http://h"}}

			got, err := r.RenderURL(c.tmpl)

			if err != nil || got != c.want {
				t.Errorf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestAValueThatWouldMoveTheRequestIsRefused(t *testing.T) {
	cases := []struct {
		name, tmpl string
		data       map[string]string
	}{
		{"dot dot as a segment", "http://h/items/{{v}}", map[string]string{"v": ".."}},
		{"dot as a segment", "http://h/items/{{v}}/x", map[string]string{"v": "."}},
		{"dot dot made of two", "http://h/{{v}}{{w}}/x", map[string]string{"v": ".", "w": "."}},
		{"dot dot completed by the template", "http://h/.{{v}}/x", map[string]string{"v": "."}},
		{"dot dot after a base", "{{v}}/{{w}}", map[string]string{"v": "http://h", "w": ".."}},
		{"a path in the host", "http://{{v}}/x", map[string]string{"v": "evil.test/path"}},
		{"a user in the host", "http://{{v}}/x", map[string]string{"v": "good.test@evil.test"}},
		{"a query in the host", "http://{{v}}/x", map[string]string{"v": "evil.test?"}},
		{"unset", "http://h/{{v}}", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Renderer{Data: c.data}.RenderURL(c.tmpl)

			if err == nil {
				t.Errorf("rendered %q, want it refused", got)
			}
		})
	}
}
