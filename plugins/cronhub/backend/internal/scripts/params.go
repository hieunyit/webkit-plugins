package scripts

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"unicode/utf8"

	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

// Parameter types of the contract (section 6.3).
const (
	TypeString  = "string"
	TypeInteger = "integer"
	TypeBoolean = "boolean"
	TypeEnum    = "enum"
)

const (
	maxStringLength   = 1024
	maxEnumValues     = 64
	maxEnumValueBytes = 128
	maxPatternBytes   = 512
	maxDescriptionLen = 512
)

var (
	paramName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	// RootSafeString is the fixed safe set of a Manual string parameter of a root revision (section 6.3). A pattern
	// alone is not enough, because an author can write a permissive one: the value must match both.
	RootSafeString = regexp.MustCompile(`^[A-Za-z0-9._:/@+-]{1,256}$`)
)

// Param is one entry of the parameters contract. Pointer fields tell "absent" from zero.
type Param struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Default     any      `json:"default,omitempty"`
	Manual      bool     `json:"manual"`
	Description string   `json:"description,omitempty"`
	MaxLength   *int     `json:"max_length,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	Min         *int64   `json:"min,omitempty"`
	Max         *int64   `json:"max,omitempty"`
	Values      []string `json:"values,omitempty"`
}

// anchored compiles a contract pattern the way the server applies it: matched against the whole value.
func anchored(pattern string) (*regexp.Regexp, error) {
	return regexp.Compile(`^(?:` + pattern + `)$`)
}

// Normalize validates the contract and returns it with the defaults of the schema applied (a string without
// max_length gets 1024). It reports every problem as a field error under /parameters/<i>/<field>.
func Normalize(in []Param) ([]Param, []apierr.FieldError) {
	var errs []apierr.FieldError
	bad := func(i int, field, code, msg string) {
		errs = append(errs, apierr.Field("/parameters/"+strconv.Itoa(i)+"/"+field, code, msg))
	}
	if len(in) > MaxParameters {
		return nil, []apierr.FieldError{apierr.Field("/parameters", apierr.FieldTooLong, "At most 32 parameters")}
	}
	out := make([]Param, len(in))
	seen := map[string]bool{}
	for i, p := range in {
		out[i] = p
		switch {
		case !paramName.MatchString(p.Name):
			bad(i, "name", apierr.FieldInvalidFormat, "Name must match ^[a-z][a-z0-9_]{0,31}$")
		case seen[p.Name]:
			bad(i, "name", apierr.FieldDuplicate, "Duplicate parameter name")
		}
		seen[p.Name] = true
		if utf8.RuneCountInString(p.Description) > maxDescriptionLen {
			bad(i, "description", apierr.FieldTooLong, "Description must be at most 512 characters")
		} else if fe := TextError("/parameters/"+strconv.Itoa(i)+"/description", p.Description); fe != nil {
			errs = append(errs, *fe)
		} else if ContainsBlocking(p.Description) {
			errs = append(errs, secretField(i, "description"))
		}
		// Fields that belong to another type are refused, so a contract has one meaning.
		stray := func(field string, present bool) {
			if present {
				bad(i, field, apierr.FieldInvalidFormat, field+" does not apply to type "+p.Type)
			}
		}
		switch p.Type {
		case TypeString:
			stray("min", p.Min != nil)
			stray("max", p.Max != nil)
			stray("values", len(p.Values) > 0)
			switch n := p.MaxLength; {
			case n == nil:
				v := maxStringLength
				out[i].MaxLength = &v
			case *n < 1 || *n > maxStringLength:
				bad(i, "max_length", apierr.FieldOutOfRange, "max_length must be between 1 and 1024")
			}
			if len(p.Pattern) > maxPatternBytes {
				bad(i, "pattern", apierr.FieldTooLong, "Pattern must be at most 512 bytes")
			} else if p.Pattern != "" {
				if fe := TextError("/parameters/"+strconv.Itoa(i)+"/pattern", p.Pattern); fe != nil {
					errs = append(errs, *fe)
				} else if _, err := anchored(p.Pattern); err != nil {
					bad(i, "pattern", apierr.FieldInvalidFormat, "Pattern is not a valid RE2 expression")
				} else if ContainsBlocking(p.Pattern) {
					errs = append(errs, secretField(i, "pattern"))
				}
			}
		case TypeInteger:
			stray("max_length", p.MaxLength != nil)
			stray("pattern", p.Pattern != "")
			stray("values", len(p.Values) > 0)
			switch {
			case p.Min == nil:
				bad(i, "min", apierr.FieldRequired, "An integer parameter needs min")
			case p.Max == nil:
				bad(i, "max", apierr.FieldRequired, "An integer parameter needs max")
			case *p.Min > *p.Max:
				bad(i, "min", apierr.FieldOutOfRange, "min must not be greater than max")
			}
		case TypeBoolean:
			stray("max_length", p.MaxLength != nil)
			stray("pattern", p.Pattern != "")
			stray("min", p.Min != nil)
			stray("max", p.Max != nil)
			stray("values", len(p.Values) > 0)
		case TypeEnum:
			stray("max_length", p.MaxLength != nil)
			stray("pattern", p.Pattern != "")
			stray("min", p.Min != nil)
			stray("max", p.Max != nil)
			switch n := len(p.Values); {
			case n < 1:
				bad(i, "values", apierr.FieldRequired, "An enum needs 1 to 64 values")
			case n > maxEnumValues:
				bad(i, "values", apierr.FieldTooLong, "An enum has at most 64 values")
			default:
				dup := map[string]bool{}
				for j, v := range p.Values {
					field := "values/" + strconv.Itoa(j)
					switch {
					case v == "" || len(v) > maxEnumValueBytes || !utf8.ValidString(v):
						bad(i, field, apierr.FieldInvalidFormat, "An enum value is 1 to 128 bytes of UTF-8")
					case dup[v]:
						bad(i, field, apierr.FieldDuplicate, "Duplicate enum value")
					case TextError("", v) != nil:
						errs = append(errs, *TextError("/parameters/"+strconv.Itoa(i)+"/"+field, v))
					case ContainsBlocking(v):
						errs = append(errs, secretField(i, field))
					}
					dup[v] = true
				}
			}
		default:
			bad(i, "type", apierr.FieldNotInEnum, "Type must be string, integer, boolean or enum")
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	// Defaults are checked last, against the now valid contract.
	for i, p := range out {
		if p.Default == nil {
			continue
		}
		if ds, ok := p.Default.(string); ok && TextError("", ds) != nil {
			errs = append(errs, *TextError("/parameters/"+strconv.Itoa(i)+"/default", ds))
		} else if err := ValidateValue(p, p.Default, false); err != nil {
			errs = append(errs, apierr.Field("/parameters/"+strconv.Itoa(i)+"/default", apierr.FieldInvalidFormat, err.Error()))
		} else if s, ok := p.Default.(string); ok && ContainsBlocking(s) {
			errs = append(errs, secretField(i, "default"))
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

func secretField(i int, field string) apierr.FieldError {
	return apierr.Field("/parameters/"+strconv.Itoa(i)+"/"+field, "script_contains_secret", "A parameter must not carry a secret")
}

// ValidateValue checks one value against its contract entry. root additionally applies the fixed safe set to a
// string or enum value: every string a root script receives must be inside it. The message never repeats the value.
func ValidateValue(p Param, v any, root bool) error {
	switch p.Type {
	case TypeString:
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("must be a string")
		}
		max := maxStringLength
		if p.MaxLength != nil {
			max = *p.MaxLength
		}
		if utf8.RuneCountInString(s) > max {
			return fmt.Errorf("must be at most %d characters", max)
		}
		if p.Pattern != "" {
			re, err := anchored(p.Pattern)
			if err != nil || !re.MatchString(s) {
				return fmt.Errorf("does not match the pattern of the parameter")
			}
		}
		if root && !RootSafeString.MatchString(s) {
			return fmt.Errorf("must match ^[A-Za-z0-9._:/@+-]{1,256}$")
		}
	case TypeInteger:
		n, ok := integerOf(v)
		if !ok {
			return fmt.Errorf("must be an integer")
		}
		if p.Min != nil && n < *p.Min || p.Max != nil && n > *p.Max {
			return fmt.Errorf("must be between %d and %d", derefOr(p.Min, math.MinInt64), derefOr(p.Max, math.MaxInt64))
		}
	case TypeBoolean:
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("must be a boolean")
		}
	case TypeEnum:
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("must be one of the enum values")
		}
		if !slices.Contains(p.Values, s) {
			return fmt.Errorf("must be one of the enum values")
		}
		// An enum value reaches a root script as a string like any other (section 6.3).
		if root && !RootSafeString.MatchString(s) {
			return fmt.Errorf("must match ^[A-Za-z0-9._:/@+-]{1,256}$")
		}
	default:
		return fmt.Errorf("unknown type")
	}
	return nil
}

func derefOr(p *int64, d int64) int64 {
	if p == nil {
		return d
	}
	return *p
}

// integerOf accepts the forms JSON decoding produces for a whole number.
func integerOf(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		if n == math.Trunc(n) && math.Abs(n) <= 1<<53 {
			return int64(n), true
		}
	case json.Number:
		// A value decoded with UseNumber keeps all 64 bits; "1.0" or "1e3" is not an integer here.
		if i, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
			return i, true
		}
	}
	return 0, false
}

// Canonical returns a valid value in the one form the server stores, digests and delivers: a string, an int64 or a
// bool. It is applied after ValidateValue, so an integer is whole whatever JSON form it arrived in.
func Canonical(p Param, v any) any {
	if p.Type == TypeInteger {
		if n, ok := integerOf(v); ok {
			return n
		}
	}
	return v
}

// RootErrors applies the static part of the root restriction of section 6.3 to a stored contract: a Manual string
// parameter of a revision that runs as root has values that must match both its own pattern and the safe set
// (ValidateValue with root true does that for each value), so its default, if any, has to be inside the safe set
// too. The caller (the revision write, a later PR) reports each as 422 /parameters/<i>.
func RootErrors(contract []Param) []apierr.FieldError {
	var errs []apierr.FieldError
	for i, p := range contract {
		if !p.Manual || p.Type != TypeString || p.Default == nil {
			continue
		}
		if err := ValidateValue(p, p.Default, true); err != nil {
			errs = append(errs, apierr.Field("/parameters/"+strconv.Itoa(i)+"/default", apierr.FieldInvalidFormat,
				"The default of a Manual string parameter of a root script "+err.Error()))
		}
	}
	return errs
}
