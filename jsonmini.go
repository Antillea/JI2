package main

import (
	"errors"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Tiny JSON encoder/decoder for the web console API. Replacing encoding/json
// (which on Go 1.27 pulls json/v2, jsontext, math/big ...) keeps the static
// binary several hundred KB smaller. Only the subset actually used by the
// console is implemented: objects, arrays, strings, booleans, numbers, null,
// flat structs with json tags, maps with string keys and slices.

// ---------------------------------------------------------------------------
// encoder
// ---------------------------------------------------------------------------

func marshalJSON(v any) []byte {
	b := make([]byte, 0, 512)
	b = appendJSONValue(b, reflect.ValueOf(v))
	return b
}

func appendJSONValue(b []byte, v reflect.Value) []byte {
	if !v.IsValid() {
		return append(b, "null"...)
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return append(b, "null"...)
		}
		return appendJSONValue(b, v.Elem())
	case reflect.String:
		return appendJSONString(b, v.String())
	case reflect.Bool:
		if v.Bool() {
			return append(b, "true"...)
		}
		return append(b, "false"...)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.AppendInt(b, v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.AppendUint(b, v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return strconv.AppendFloat(b, v.Float(), 'f', -1, 64)
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			return append(b, "null"...)
		}
		b = append(b, '[')
		for i := 0; i < v.Len(); i++ {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendJSONValue(b, v.Index(i))
		}
		return append(b, ']')
	case reflect.Map:
		if v.IsNil() {
			return append(b, "null"...)
		}
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
		b = append(b, '{')
		for i, k := range keys {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendJSONString(b, k.String())
			b = append(b, ':')
			b = appendJSONValue(b, v.MapIndex(k))
		}
		return append(b, '}')
	case reflect.Struct:
		b = append(b, '{')
		first := true
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" {
				continue
			}
			name, omitEmpty := parseJSONTag(f)
			if name == "-" {
				continue
			}
			fv := v.Field(i)
			if omitEmpty && fv.IsZero() {
				continue
			}
			if !first {
				b = append(b, ',')
			}
			first = false
			b = appendJSONString(b, name)
			b = append(b, ':')
			b = appendJSONValue(b, fv)
		}
		return append(b, '}')
	}
	return append(b, "null"...)
}

func parseJSONTag(f reflect.StructField) (name string, omitEmpty bool) {
	tag := f.Tag.Get("json")
	if tag == "" {
		return f.Name, false
	}
	parts := strings.Split(tag, ",")
	name = parts[0]
	if name == "" {
		name = f.Name
	}
	for _, p := range parts[1:] {
		if p == "omitempty" {
			omitEmpty = true
		}
	}
	return name, omitEmpty
}

const jsonHex = "0123456789abcdef"

func appendJSONString(b []byte, s string) []byte {
	b = append(b, '"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < 0x80 {
			switch {
			case c == '"':
				b = append(b, '\\', '"')
			case c == '\\':
				b = append(b, '\\', '\\')
			case c == '\n':
				b = append(b, '\\', 'n')
			case c == '\r':
				b = append(b, '\\', 'r')
			case c == '\t':
				b = append(b, '\\', 't')
			case c < 0x20:
				b = append(b, '\\', 'u', '0', '0', jsonHex[c>>4], jsonHex[c&0xf])
			default:
				b = append(b, c)
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b = append(b, '\\', 'u', 'f', 'f', 'f', 'd')
			i++
			continue
		}
		if r == '\u2028' || r == '\u2029' {
			b = append(b, '\\', 'u', '2', '0', '2', jsonHex[r&0xf])
			i += size
			continue
		}
		b = append(b, s[i:i+size]...)
		i += size
	}
	return append(b, '"')
}

// ---------------------------------------------------------------------------
// decoder
// ---------------------------------------------------------------------------

type jsonParser struct {
	s     []byte
	i     int
	depth int
}

func decodeJSON(data []byte, dst any) error {
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("bad destination")
	}
	d := &jsonParser{s: data}
	d.skipWS()
	v, err := d.value()
	if err != nil {
		return err
	}
	d.skipWS()
	if d.i != len(d.s) {
		return errors.New("trailing data")
	}
	return assignJSON(rv.Elem(), v)
}

func (d *jsonParser) skipWS() {
	for d.i < len(d.s) {
		switch d.s[d.i] {
		case ' ', '\t', '\n', '\r':
			d.i++
		default:
			return
		}
	}
}

func (d *jsonParser) consume(lit string) bool {
	if d.i+len(lit) > len(d.s) || string(d.s[d.i:d.i+len(lit)]) != lit {
		return false
	}
	d.i += len(lit)
	return true
}

func (d *jsonParser) value() (any, error) {
	d.skipWS()
	if d.i >= len(d.s) {
		return nil, errors.New("unexpected end of JSON")
	}
	switch c := d.s[d.i]; {
	case c == '{':
		d.i++
		d.depth++
		if d.depth > 64 {
			return nil, errors.New("JSON too deep")
		}
		m := map[string]any{}
		d.skipWS()
		if d.i < len(d.s) && d.s[d.i] == '}' {
			d.i++
			d.depth--
			return m, nil
		}
		for {
			d.skipWS()
			if d.i >= len(d.s) || d.s[d.i] != '"' {
				return nil, errors.New("expected object key")
			}
			k, err := d.str()
			if err != nil {
				return nil, err
			}
			d.skipWS()
			if d.i >= len(d.s) || d.s[d.i] != ':' {
				return nil, errors.New("expected ':'")
			}
			d.i++
			v, err := d.value()
			if err != nil {
				return nil, err
			}
			m[k] = v
			d.skipWS()
			if d.i >= len(d.s) {
				return nil, errors.New("unexpected end of JSON")
			}
			if d.s[d.i] == ',' {
				d.i++
				continue
			}
			if d.s[d.i] == '}' {
				d.i++
				break
			}
			return nil, errors.New("expected ',' or '}'")
		}
		d.depth--
		return m, nil
	case c == '[':
		d.i++
		d.depth++
		if d.depth > 64 {
			return nil, errors.New("JSON too deep")
		}
		arr := []any{}
		d.skipWS()
		if d.i < len(d.s) && d.s[d.i] == ']' {
			d.i++
			d.depth--
			return arr, nil
		}
		for {
			v, err := d.value()
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
			d.skipWS()
			if d.i >= len(d.s) {
				return nil, errors.New("unexpected end of JSON")
			}
			if d.s[d.i] == ',' {
				d.i++
				continue
			}
			if d.s[d.i] == ']' {
				d.i++
				break
			}
			return nil, errors.New("expected ',' or ']'")
		}
		d.depth--
		return arr, nil
	case c == '"':
		return d.str()
	case c == '-' || (c >= '0' && c <= '9'):
		return d.number()
	case c == 't':
		if d.consume("true") {
			return true, nil
		}
		return nil, errors.New("invalid literal")
	case c == 'f':
		if d.consume("false") {
			return false, nil
		}
		return nil, errors.New("invalid literal")
	case c == 'n':
		if d.consume("null") {
			return nil, nil
		}
		return nil, errors.New("invalid literal")
	}
	return nil, errors.New("invalid JSON value")
}

func (d *jsonParser) number() (any, error) {
	start := d.i
	if d.s[d.i] == '-' {
		d.i++
	}
	if d.i >= len(d.s) {
		return nil, errors.New("invalid number")
	}
	if d.s[d.i] == '0' {
		d.i++
	} else if d.s[d.i] >= '1' && d.s[d.i] <= '9' {
		for d.i < len(d.s) && d.s[d.i] >= '0' && d.s[d.i] <= '9' {
			d.i++
		}
	} else {
		return nil, errors.New("invalid number")
	}
	if d.i < len(d.s) && d.s[d.i] == '.' {
		d.i++
		n := d.i
		for d.i < len(d.s) && d.s[d.i] >= '0' && d.s[d.i] <= '9' {
			d.i++
		}
		if d.i == n {
			return nil, errors.New("invalid number")
		}
	}
	if d.i < len(d.s) && (d.s[d.i] == 'e' || d.s[d.i] == 'E') {
		d.i++
		if d.i < len(d.s) && (d.s[d.i] == '+' || d.s[d.i] == '-') {
			d.i++
		}
		n := d.i
		for d.i < len(d.s) && d.s[d.i] >= '0' && d.s[d.i] <= '9' {
			d.i++
		}
		if d.i == n {
			return nil, errors.New("invalid number")
		}
	}
	f, err := strconv.ParseFloat(string(d.s[start:d.i]), 64)
	if err != nil {
		return nil, errors.New("invalid number")
	}
	return f, nil
}

func (d *jsonParser) str() (string, error) {
	d.i++ // opening quote
	var b strings.Builder
	for {
		if d.i >= len(d.s) {
			return "", errors.New("unterminated string")
		}
		c := d.s[d.i]
		if c == '"' {
			d.i++
			return b.String(), nil
		}
		if c < 0x20 {
			return "", errors.New("control character in string")
		}
		if c != '\\' {
			start := d.i
			for d.i < len(d.s) && d.s[d.i] != '"' && d.s[d.i] != '\\' && d.s[d.i] >= 0x20 {
				d.i++
			}
			b.Write(d.s[start:d.i])
			continue
		}
		d.i++
		if d.i >= len(d.s) {
			return "", errors.New("unterminated escape")
		}
		e := d.s[d.i]
		d.i++
		switch e {
		case '"', '\\', '/':
			b.WriteByte(e)
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'u':
			r, err := d.hex4()
			if err != nil {
				return "", err
			}
			if utf16.IsSurrogate(r) && d.i+1 < len(d.s) && d.s[d.i] == '\\' && d.s[d.i+1] == 'u' {
				save := d.i
				d.i += 2
				r2, err2 := d.hex4()
				if dec := utf16.DecodeRune(r, r2); err2 == nil && dec != utf8.RuneError {
					r = dec
				} else {
					d.i = save
				}
			}
			b.WriteRune(r)
		default:
			return "", errors.New("invalid escape")
		}
	}
}

func (d *jsonParser) hex4() (rune, error) {
	if d.i+4 > len(d.s) {
		return 0, errors.New("invalid unicode escape")
	}
	var r rune
	for k := 0; k < 4; k++ {
		c := d.s[d.i+k]
		var v byte
		switch {
		case c >= '0' && c <= '9':
			v = c - '0'
		case c >= 'a' && c <= 'f':
			v = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			v = c - 'A' + 10
		default:
			return 0, errors.New("invalid unicode escape")
		}
		r = r<<4 | rune(v)
	}
	d.i += 4
	return r, nil
}

func assignJSON(dst reflect.Value, v any) error {
	if !dst.CanSet() {
		return nil
	}
	if v == nil {
		dst.SetZero()
		return nil
	}
	switch dst.Kind() {
	case reflect.Interface:
		if dst.NumMethod() != 0 {
			return errors.New("unsupported interface type")
		}
		dst.Set(reflect.ValueOf(v))
		return nil
	case reflect.String:
		s, ok := v.(string)
		if !ok {
			return errors.New("type mismatch")
		}
		dst.SetString(s)
		return nil
	case reflect.Bool:
		bv, ok := v.(bool)
		if !ok {
			return errors.New("type mismatch")
		}
		dst.SetBool(bv)
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		f, ok := v.(float64)
		if !ok {
			return errors.New("type mismatch")
		}
		iv := int64(f)
		if float64(iv) != f || dst.OverflowInt(iv) {
			return errors.New("type mismatch")
		}
		dst.SetInt(iv)
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		f, ok := v.(float64)
		if !ok || f < 0 {
			return errors.New("type mismatch")
		}
		uv := uint64(f)
		if float64(uv) != f || dst.OverflowUint(uv) {
			return errors.New("type mismatch")
		}
		dst.SetUint(uv)
		return nil
	case reflect.Float32, reflect.Float64:
		f, ok := v.(float64)
		if !ok {
			return errors.New("type mismatch")
		}
		dst.SetFloat(f)
		return nil
	case reflect.Pointer:
		nv := reflect.New(dst.Type().Elem())
		if err := assignJSON(nv.Elem(), v); err != nil {
			return err
		}
		dst.Set(nv)
		return nil
	case reflect.Slice:
		arr, ok := v.([]any)
		if !ok {
			return errors.New("type mismatch")
		}
		ns := reflect.MakeSlice(dst.Type(), len(arr), len(arr))
		for i, el := range arr {
			if err := assignJSON(ns.Index(i), el); err != nil {
				return err
			}
		}
		dst.Set(ns)
		return nil
	case reflect.Map:
		m, ok := v.(map[string]any)
		if !ok || dst.Type().Key().Kind() != reflect.String {
			return errors.New("type mismatch")
		}
		if dst.IsNil() {
			dst.Set(reflect.MakeMap(dst.Type()))
		}
		for k, val := range m {
			ev := reflect.New(dst.Type().Elem()).Elem()
			if err := assignJSON(ev, val); err != nil {
				return err
			}
			dst.SetMapIndex(reflect.ValueOf(k).Convert(dst.Type().Key()), ev)
		}
		return nil
	case reflect.Struct:
		m, ok := v.(map[string]any)
		if !ok {
			return errors.New("type mismatch")
		}
		t := dst.Type()
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" {
				continue
			}
			name, _ := parseJSONTag(f)
			if name == "-" {
				continue
			}
			val, ok := m[name]
			if !ok {
				continue
			}
			if err := assignJSON(dst.Field(i), val); err != nil {
				return err
			}
		}
		return nil
	}
	return errors.New("unsupported destination type")
}
