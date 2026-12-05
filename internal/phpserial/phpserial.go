// Package phpserial reads and writes the values PHP's serialize makes for
// JSON-shaped data: null, booleans, integers, floats, strings, and arrays.
// Laravel's encrypt serializes the value before encrypting it, so encrypted
// settings written by the PHP package hold this format.
package phpserial

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
)

// ErrSyntax is returned for input that isn't a serialized PHP value this
// package reads, such as an object.
var ErrSyntax = errors.New("phpserial: not a serialized PHP value")

// Marshal returns the PHP serialization of the JSON value data. JSON objects
// become arrays with string keys and JSON arrays become lists.
func Marshal(data json.RawMessage) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := write(&out, value); err != nil {
		return nil, err
	}

	return out.Bytes(), nil
}

func write(out *bytes.Buffer, value any) error {
	switch v := value.(type) {
	case nil:
		out.WriteString("N;")
	case bool:
		if v {
			out.WriteString("b:1;")
		} else {
			out.WriteString("b:0;")
		}
	case json.Number:
		if i, err := v.Int64(); err == nil {
			fmt.Fprintf(out, "i:%d;", i)
			return nil
		}
		f, err := v.Float64()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "d:%s;", strconv.FormatFloat(f, 'g', -1, 64))
	case string:
		// PHP strings aren't escaped: the byte length says where they end.
		fmt.Fprintf(out, "s:%d:\"%s\";", len(v), v)
	case []any:
		fmt.Fprintf(out, "a:%d:{", len(v))
		for i, item := range v {
			fmt.Fprintf(out, "i:%d;", i)
			if err := write(out, item); err != nil {
				return err
			}
		}
		out.WriteString("}")
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		fmt.Fprintf(out, "a:%d:{", len(v))
		for _, key := range keys {
			// PHP stores integer-like keys as integers.
			if i, err := strconv.ParseInt(key, 10, 64); err == nil && strconv.FormatInt(i, 10) == key {
				fmt.Fprintf(out, "i:%d;", i)
			} else {
				if err := write(out, key); err != nil {
					return err
				}
			}
			if err := write(out, v[key]); err != nil {
				return err
			}
		}
		out.WriteString("}")
	default:
		return fmt.Errorf("phpserial: can't serialize %T", value)
	}

	return nil
}

// Unmarshal returns the JSON form of a serialized PHP value. An array whose
// keys are 0, 1, 2, ... becomes a JSON array, and any other array an object.
func Unmarshal(data []byte) (json.RawMessage, error) {
	r := &reader{data: data}
	value, err := r.value()
	if err != nil {
		return nil, err
	}
	if r.pos != len(r.data) {
		return nil, ErrSyntax
	}

	return json.Marshal(value)
}

type reader struct {
	data []byte
	pos  int
}

func (r *reader) value() (any, error) {
	if r.pos+1 >= len(r.data) {
		return nil, ErrSyntax
	}
	kind := r.data[r.pos]
	if kind == 'N' {
		if r.data[r.pos+1] != ';' {
			return nil, ErrSyntax
		}
		r.pos += 2
		return nil, nil
	}
	if r.data[r.pos+1] != ':' {
		return nil, ErrSyntax
	}
	r.pos += 2

	switch kind {
	case 'b':
		token, err := r.until(';')
		if err != nil || (token != "0" && token != "1") {
			return nil, ErrSyntax
		}
		return token == "1", nil
	case 'i':
		token, err := r.until(';')
		if err != nil {
			return nil, err
		}
		i, err := strconv.ParseInt(token, 10, 64)
		if err != nil {
			return nil, ErrSyntax
		}
		return i, nil
	case 'd':
		token, err := r.until(';')
		if err != nil {
			return nil, err
		}
		switch token {
		case "INF":
			return math.Inf(1), nil
		case "-INF":
			return math.Inf(-1), nil
		case "NAN":
			return math.NaN(), nil
		}
		f, err := strconv.ParseFloat(token, 64)
		if err != nil {
			return nil, ErrSyntax
		}
		return json.Number(strconv.FormatFloat(f, 'g', -1, 64)), nil
	case 's':
		return r.string()
	case 'a':
		return r.array()
	}

	return nil, ErrSyntax
}

// until returns the text up to sep and moves past sep.
func (r *reader) until(sep byte) (string, error) {
	end := bytes.IndexByte(r.data[r.pos:], sep)
	if end < 0 {
		return "", ErrSyntax
	}
	token := string(r.data[r.pos : r.pos+end])
	r.pos += end + 1

	return token, nil
}

func (r *reader) string() (string, error) {
	token, err := r.until(':')
	if err != nil {
		return "", err
	}
	n, err := strconv.Atoi(token)
	if err != nil || n < 0 || r.pos+n+3 > len(r.data) || r.data[r.pos] != '"' {
		return "", ErrSyntax
	}
	start := r.pos + 1
	if r.data[start+n] != '"' || r.data[start+n+1] != ';' {
		return "", ErrSyntax
	}
	r.pos = start + n + 2

	return string(r.data[start : start+n]), nil
}

func (r *reader) array() (any, error) {
	token, err := r.until(':')
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(token)
	if err != nil || n < 0 || r.pos >= len(r.data) || r.data[r.pos] != '{' {
		return nil, ErrSyntax
	}
	r.pos++

	keys := make([]string, 0, n)
	values := make([]any, 0, n)
	list := true
	for i := range n {
		key, err := r.value()
		if err != nil {
			return nil, err
		}
		switch k := key.(type) {
		case int64:
			list = list && k == int64(i)
			keys = append(keys, strconv.FormatInt(k, 10))
		case string:
			list = false
			keys = append(keys, k)
		default:
			return nil, ErrSyntax
		}
		value, err := r.value()
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	if r.pos >= len(r.data) || r.data[r.pos] != '}' {
		return nil, ErrSyntax
	}
	r.pos++

	if list {
		return values, nil
	}
	object := make(map[string]any, n)
	for i, key := range keys {
		object[key] = values[i]
	}

	return object, nil
}
