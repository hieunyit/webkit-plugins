package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Arguments and environment of a managed script (managed-scripts.md 6.3, 6.6, 6.9).

const maxArguments = 64

var paramNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// parseArguments decodes the effective arguments of a claim or grant: a JSON object of string, integer (exact 64-bit)
// and boolean values. Absent means none.
func parseArguments(raw json.RawMessage) (map[string]any, error) {
	out := map[string]any{}
	if len(raw) == 0 {
		return out, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var values map[string]any
	if err := d.Decode(&values); err != nil || values == nil {
		return nil, errors.New("script arguments must be a JSON object")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("unexpected data after the script arguments")
	}
	if len(values) > maxArguments {
		return nil, errors.New("too many script arguments")
	}
	for name, v := range values {
		if !paramNamePattern.MatchString(name) {
			return nil, fmt.Errorf("invalid script argument name %q", name)
		}
		switch x := v.(type) {
		case string:
			if strings.IndexByte(x, 0) >= 0 || len(x) > 4096 {
				return nil, fmt.Errorf("script argument %s is not a valid string", name)
			}
			out[name] = x
		case bool:
			out[name] = x
		case json.Number:
			n, err := strconv.ParseInt(x.String(), 10, 64)
			if err != nil {
				return nil, fmt.Errorf("script argument %s is not an integer", name)
			}
			out[name] = n
		default:
			return nil, fmt.Errorf("script argument %s has an unsupported type", name)
		}
	}
	return out, nil
}

// canonicalArguments is the canonical JSON of the arguments, the bytes the Local snapshot digest covers: keys sorted,
// no whitespace, integers in base 10 (Go encoding/json of map[string]any, the server's canonicalJSON).
func canonicalArguments(values map[string]any) string {
	if values == nil {
		return "{}"
	}
	data, _ := json.Marshal(values)
	return string(data)
}

// scriptEnvironment is the whole environment of a script; nothing is inherited from the runner. Parameters arrive as
// CRONHUB_PARAM_<NAME>, never as argv and never interpolated.
func scriptEnvironment(home string, ids map[string]string, args map[string]any) []string {
	env := []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8", "HOME=" + home}
	for _, key := range []string{"CRONHUB_JOB_ID", "CRONHUB_EXECUTION_ID", "CRONHUB_ATTEMPT_ID", "CRONHUB_SCHEDULED_FOR"} {
		if v := ids[key]; v != "" {
			env = append(env, key+"="+v)
		}
	}
	names := make([]string, 0, len(args))
	for name := range args {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		var value string
		switch v := args[name].(type) {
		case string:
			value = v
		case int64:
			value = strconv.FormatInt(v, 10)
		case bool:
			value = strconv.FormatBool(v)
		default:
			continue
		}
		env = append(env, "CRONHUB_PARAM_"+strings.ToUpper(name)+"="+value)
	}
	return env
}

func formatTick(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
