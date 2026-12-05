package phpserial_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/reusserdesign/laravel-go-settings/internal/phpserial"
)

// The serialized forms are what PHP's serialize returns for the same values.
var cases = []struct {
	json, php string
}{
	{`null`, `N;`},
	{`true`, `b:1;`},
	{`false`, `b:0;`},
	{`42`, `i:42;`},
	{`-7`, `i:-7;`},
	{`0.5`, `d:0.5;`},
	{`"hunter2"`, `s:7:"hunter2";`},
	{`"héllo \"quoted\""`, `s:15:"héllo "quoted"";`},
	{`""`, `s:0:"";`},
	{`[]`, `a:0:{}`},
	{`["a","b"]`, `a:2:{i:0;s:1:"a";i:1;s:1:"b";}`},
	{`{"name":"Freek","tags":[1,2]}`, `a:2:{s:4:"name";s:5:"Freek";s:4:"tags";a:2:{i:0;i:1;i:1;i:2;}}`},
	{`{"3":"x","a":null}`, `a:2:{i:3;s:1:"x";s:1:"a";N;}`},
}

func TestMarshal(t *testing.T) {
	for _, c := range cases {
		got, err := phpserial.Marshal(json.RawMessage(c.json))
		if err != nil || string(got) != c.php {
			t.Errorf("Marshal(%s) = %s, %v, want %s", c.json, got, err, c.php)
		}
	}
}

func TestUnmarshal(t *testing.T) {
	for _, c := range cases {
		got, err := phpserial.Unmarshal([]byte(c.php))
		if err != nil {
			t.Errorf("Unmarshal(%s): %v", c.php, err)
			continue
		}
		var want, have any
		_ = json.Unmarshal([]byte(c.json), &want)
		_ = json.Unmarshal(got, &have)
		if string(must(json.Marshal(want))) != string(must(json.Marshal(have))) {
			t.Errorf("Unmarshal(%s) = %s, want %s", c.php, got, c.json)
		}
	}

	// PHP writes floats in other forms too.
	for php, want := range map[string]string{`d:1.0E+25;`: `1e+25`, `d:-0.25;`: `-0.25`, `d:3;`: `3`} {
		if got, err := phpserial.Unmarshal([]byte(php)); err != nil || string(got) != want {
			t.Errorf("Unmarshal(%s) = %s, %v, want %s", php, got, err, want)
		}
	}
}

func TestUnmarshalRefusesWhatItDoesntRead(t *testing.T) {
	for _, php := range []string{
		``,
		`hello`,
		`{"json":true}`,
		`O:8:"stdClass":0:{}`,
		`s:5:"abc";`,
		`s:3:"abc"`,
		`i:4`,
		`i:x;`,
		`b:2;`,
		`a:1:{i:0;i:1;`,
		`a:1:{d:0.5;i:1;}`,
		`i:1;i:2;`,
		`d:INF;`,
	} {
		if _, err := phpserial.Unmarshal([]byte(php)); err == nil {
			t.Errorf("Unmarshal(%q) succeeded", php)
		} else if php != `d:INF;` && !errors.Is(err, phpserial.ErrSyntax) {
			t.Errorf("Unmarshal(%q): %v, want ErrSyntax", php, err)
		}
	}
}

func TestMarshalRefusesInvalidJSON(t *testing.T) {
	if _, err := phpserial.Marshal(json.RawMessage(`{`)); err == nil {
		t.Error("Marshal of invalid JSON succeeded")
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
