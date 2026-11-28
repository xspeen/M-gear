package server

import "testing"

func TestAutoSynthTarget(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		target string
		param  string
		ok     bool
	}{
		{
			name:   "url query parameter wins",
			text:   `POST /login 403; see https://shop.example/api/search?q=test for details`,
			target: "https://shop.example/api/search?q=test",
			param:  "q",
			ok:     true,
		},
		{
			name:   "deterministic pick among several parameters",
			text:   `blocked at https://x.test/f?user=1&id=2`,
			target: "https://x.test/f?user=1&id=2",
			param:  "id", // alphabetically first
			ok:     true,
		},
		{
			name:   "explicit parameter mention without query string",
			text:   `XSS in the name field: parameter "name" of https://blog.test/post reflected verbatim`,
			target: "https://blog.test/post",
			param:  "name",
			ok:     true,
		},
		{
			name:   "no url",
			text:   "the login form reflects whatever you type into the name field",
			ok:     false,
		},
		{
			name:   "url but nothing injectable",
			text:   `hard404 on https://static.test/robots.txt`,
			target: "",
			param:  "",
			ok:     false,
		},
		{
			name:   "trailing sentence punctuation is trimmed",
			text:   `see https://a.test/x?i=1. then run the PoC.`,
			target: "https://a.test/x?i=1",
			param:  "i",
			ok:     true,
		},
		{
			// The trailing ' belongs to the SQLi payload, not the URL: the
			// URL regex stops there, which is what the sender should request.
			name:   "json evidence payload",
			text:   `{"summary":"sqli","evidence":{"poc":"GET https://v.test/item?id=1' ORDER BY 1-- 500"}}`,
			target: "https://v.test/item?id=1",
			param:  "id",
			ok:     true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			target, param, ok := autoSynthTarget(c.text)
			if ok != c.ok {
				t.Fatalf("ok = %v, want %v (target %q param %q)", ok, c.ok, target, param)
			}
			if !c.ok {
				return
			}
			if target != c.target {
				t.Errorf("target = %q, want %q", target, c.target)
			}
			if param != c.param {
				t.Errorf("param = %q, want %q", param, c.param)
			}
		})
	}
}
