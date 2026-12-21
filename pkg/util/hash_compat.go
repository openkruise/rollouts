/*
Copyright 2026 The Kruise Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package util

import (
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/davecgh/go-spew/spew"
	v1 "k8s.io/api/core/v1"
)

// The pod template hash is stored in Rollout and BatchRelease status and compared on every
// reconcile. It is the spew dump of the PodTemplateSpec, and spew prints every struct field,
// including the nil ones. Each k8s.io/api release that adds a field to PodSpec (or anything
// below it) therefore changed the hash of every existing template, which makes a controller
// upgrade look like a new release to every Rollout in flight.
//
// To keep the hash stable, fields that are not part of hashBaselineFields are removed from the
// dump while they hold their zero value. A template that does not use a newer field hashes
// exactly as it did with the baseline k8s.io/api version, and a template that does use it still
// changes the hash when the field changes.

type podTemplateHashFields struct {
	// tokens are the spew renderings of zero valued fields that are not part of the baseline.
	tokens []string
	// scopedTokens are tokens that render like a baseline field of another struct. They are only
	// removed from the structs they belong to, keyed by the type name spew prints for the struct.
	scopedTokens map[string][]string
	// unsupported lists new fields whose zero value cannot be recognized in the dump (non pointer
	// structs). The unit tests fail while this is not empty.
	unsupported []string
	// typeChanged lists baseline fields whose Go type differs from the baseline. Templates that
	// set them hash differently from the baseline.
	typeChanged []string
}

var (
	podTemplateHashFieldsOnce sync.Once
	podTemplateHashFieldsInfo podTemplateHashFields
)

func getPodTemplateHashFields() *podTemplateHashFields {
	podTemplateHashFieldsOnce.Do(func() {
		podTemplateHashFieldsInfo = buildPodTemplateHashFields()
	})
	return &podTemplateHashFieldsInfo
}

func buildPodTemplateHashFields() podTemplateHashFields {
	var info podTemplateHashFields
	seen := map[reflect.Type]bool{}
	type scopedToken struct{ structType, token string }
	tokens := map[string]struct{}{}
	known := map[string]struct{}{}
	scoped := map[scopedToken]struct{}{}
	var added []scopedToken
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
			t = t.Elem()
		}
		if t.Kind() == reflect.Map {
			walk(t.Key())
			walk(t.Elem())
			return
		}
		if t.Kind() != reflect.Struct || seen[t] {
			return
		}
		seen[t] = true
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			key := t.String() + "." + f.Name
			baselineType, ok := hashBaselineFields[key]
			switch {
			case !ok:
				// Do not descend: the field type is new too, its fields must not be matched.
				zero, supported := zeroSpewValues(f.Type)
				if !supported {
					info.unsupported = append(info.unsupported, key)
					continue
				}
				for _, z := range zero {
					tok := f.Name + ":(" + f.Type.String() + ")" + z
					tokens[tok] = struct{}{}
					added = append(added, scopedToken{t.String(), tok})
				}
			case baselineType != f.Type.String():
				info.typeChanged = append(info.typeChanged, key)
			default:
				known[f.Name+":("+f.Type.String()+")"] = struct{}{}
				walk(f.Type)
			}
		}
	}
	walk(reflect.TypeOf(v1.PodTemplateSpec{}))
	colliding := map[string]struct{}{}
	for tok := range tokens {
		for k := range known {
			if strings.HasPrefix(tok, k) {
				colliding[tok] = struct{}{}
			}
		}
	}
	for tok := range tokens {
		if _, ok := colliding[tok]; !ok {
			info.tokens = append(info.tokens, tok)
		}
	}
	info.scopedTokens = map[string][]string{}
	for _, a := range added {
		if _, ok := colliding[a.token]; ok {
			if _, dup := scoped[a]; !dup {
				scoped[a] = struct{}{}
				info.scopedTokens[a.structType] = append(info.scopedTokens[a.structType], a.token)
			}
		}
	}
	sort.Strings(info.tokens)
	sort.Strings(info.unsupported)
	sort.Strings(info.typeChanged)
	return info
}

// zeroSpewValues returns how spew renders the zero values of a field of type t, after the
// "(type)" prefix. The second result is false when the zero value is not recognizable.
func zeroSpewValues(t reflect.Type) ([]string, bool) {
	switch t.Kind() {
	case reflect.Pointer, reflect.Interface:
		return []string{"<nil>"}, true
	case reflect.Slice:
		return []string{"<nil>", "[]"}, true
	case reflect.Map:
		return []string{"<nil>", "map[]"}, true
	case reflect.String:
		return []string{""}, true
	case reflect.Bool:
		return []string{"false"}, true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return []string{"0"}, true
	}
	return nil, false
}

// spewPodTemplate renders the template the way DeepHashObject does, minus the zero valued fields
// that are not part of the baseline.
func spewPodTemplate(template *v1.PodTemplateSpec) string {
	printer := spew.ConfigState{
		Indent:         " ",
		SortKeys:       true,
		DisableMethods: true,
		SpewKeys:       true,
	}
	dump := printer.Sprintf("%#v", *template)
	info := getPodTemplateHashFields()
	for structType, toks := range info.scopedTokens {
		dump = removeScopedTokens(dump, structType, toks)
	}
	for _, tok := range info.tokens {
		// fields are separated by a single space and a struct is wrapped in braces: drop the token
		// together with one of its separators, matching the whole field name.
		dump = strings.ReplaceAll(dump, " "+tok+" ", " ")
		dump = strings.ReplaceAll(dump, "{"+tok+" ", "{")
		dump = strings.ReplaceAll(dump, " "+tok+"}", "}")
	}
	return dump
}

// removeScopedTokens removes the given field tokens from the structs of the given type only. Spew
// prints a struct as "(T){f1:(t1)v1 f2:(t2)v2}", a pointer as "(*T){...}" and the elements of a
// slice as "([]T)[{...} {...}]".
func removeScopedTokens(dump, structType string, toks []string) string {
	var out strings.Builder
	last := 0
	for i := 0; i < len(dump); i++ {
		if dump[i] != '(' {
			continue
		}
		open := -1
		for _, header := range []string{"(" + structType + "){", "(*" + structType + "){"} {
			if strings.HasPrefix(dump[i:], header) {
				open = i + len(header) - 1
			}
		}
		if open >= 0 {
			end := matchingBrace(dump, open)
			if end < 0 {
				continue
			}
			out.WriteString(dump[last:open])
			out.WriteString(removeTopLevelTokens(dump[open:end+1], toks))
			last = end + 1
			i = end
			continue
		}
		for _, header := range []string{"([]" + structType + ")[", "([]*" + structType + ")["} {
			if !strings.HasPrefix(dump[i:], header) {
				continue
			}
			pos := i + len(header)
			out.WriteString(dump[last:pos])
			last = pos
			for pos < len(dump) && dump[pos] != ']' {
				// pointer elements are printed with a "(*T)" prefix
				if dump[pos] == '(' {
					if j := strings.IndexByte(dump[pos:], ')'); j >= 0 {
						pos += j + 1
					}
				}
				if pos >= len(dump) || dump[pos] != '{' {
					break
				}
				end := matchingBrace(dump, pos)
				if end < 0 {
					break
				}
				out.WriteString(dump[last:pos])
				out.WriteString(removeTopLevelTokens(dump[pos:end+1], toks))
				last = end + 1
				pos = end + 1
				if pos < len(dump) && dump[pos] == ' ' {
					pos++
				}
			}
			i = pos
			break
		}
	}
	out.WriteString(dump[last:])
	return out.String()
}

// matchingBrace returns the index of the brace closing the one at dump[open], or -1.
func matchingBrace(dump string, open int) int {
	depth := 0
	for i := open; i < len(dump); i++ {
		switch dump[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// removeTopLevelTokens removes the tokens from the fields of the struct "{...}", leaving nested
// structs alone.
func removeTopLevelTokens(seg string, toks []string) string {
	var out strings.Builder
	depth := 0
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		switch c {
		case '{':
			depth++
		case '}':
			depth--
		}
		if depth == 1 && (c == '{' || c == ' ') && i+1 < len(seg) {
			matched := ""
			for _, tok := range toks {
				if strings.HasPrefix(seg[i+1:], tok) {
					if next := i + 1 + len(tok); next < len(seg) && (seg[next] == ' ' || seg[next] == '}') {
						matched = tok
						break
					}
				}
			}
			if matched != "" {
				out.WriteByte(c)
				i += len(matched)
				// the token is gone: the separator that followed it goes too, unless it closes the struct
				if seg[i+1] == ' ' {
					i++
				} else if c == ' ' {
					// last field: drop the separator in front of it as well
					s := out.String()
					out.Reset()
					out.WriteString(s[:len(s)-1])
				}
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.String()
}
