package main

import (
	"fmt"
	"regexp"
	"strings"
)

// allowedPrefixes is the allowlist of design variable namespaces.
var allowedPrefixes = []string{
	"--color-",
	"--space-",
	"--spacing-",
	"--radius-",
	"--font-",
	"--shadow-",
}

// dangerousPatterns are checked after comment stripping and escape
// decoding so attackers cannot hide them via comments or escapes.
var dangerousPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)url\s*\(`),
	regexp.MustCompile(`(?i)expression\s*\(`),
	regexp.MustCompile(`(?i)javascript\s*:`),
	regexp.MustCompile(`(?i)vbscript\s*:`),
	regexp.MustCompile(`(?i)@import`),
	regexp.MustCompile(`(?i)</?script`),
	regexp.MustCompile(`(?i)behavior\s*:`),
	regexp.MustCompile(`(?i)-moz-binding`),
	regexp.MustCompile(`(?i)data\s*:`),
}

var customPropRe = regexp.MustCompile(`^--[a-zA-Z][a-zA-Z0-9-]*$`)

// stripComments removes CSS comments. Unterminated comments drop the
// rest of the input so nothing dangerous can hide after them.
func stripComments(css string) string {
	var out strings.Builder
	i := 0
	for i < len(css) {
		if i+1 < len(css) && css[i] == '/' && css[i+1] == '*' {
			end := strings.Index(css[i+2:], "*/")
			if end < 0 {
				break
			}
			i += 2 + end + 2
			continue
		}
		out.WriteByte(css[i])
		i++
	}
	return out.String()
}

// decodeEscapes resolves CSS backslash escapes (e.g. \75 rl -> url)
// so obfuscated dangerous tokens are detected reliably.
func decodeEscapes(s string) string {
	var out strings.Builder
	i := 0
	hexDigit := func(c byte) bool {
		return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
	}
	for i < len(s) {
		if s[i] != '\\' || i+1 >= len(s) {
			out.WriteByte(s[i])
			i++
			continue
		}
		j := i + 1
		if hexDigit(s[j]) {
			start := j
			for j < len(s) && j-start < 6 && hexDigit(s[j]) {
				j++
			}
			var code int
			if _, err := fmt.Sscanf(s[start:j], "%x", &code); err == nil && code > 0 && code <= 0x10FFFF {
				out.WriteRune(rune(code))
			}
			if j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n' || s[j] == '\r') {
				j++
			}
			i = j
			continue
		}
		out.WriteByte(s[j])
		i += 2
	}
	return out.String()
}

func isDangerous(value string) bool {
	decoded := decodeEscapes(stripComments(value))
	for _, re := range dangerousPatterns {
		if re.MatchString(decoded) {
			return true
		}
	}
	return false
}

func allowedName(name string) bool {
	if !customPropRe.MatchString(name) {
		return false
	}
	for _, p := range allowedPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func classifyKind(name string) string {
	switch {
	case strings.HasPrefix(name, "--color-"):
		return "color"
	case strings.HasPrefix(name, "--space-"), strings.HasPrefix(name, "--spacing-"):
		return "spacing"
	case strings.HasPrefix(name, "--radius-"):
		return "radius"
	default:
		return "other"
	}
}

// SanitizeCSS extracts allowed custom properties from a CSS snippet.
// It strips comments and decodes escapes before every safety check.
func SanitizeCSS(css string) (vars []ImportVariable, rejected []rejectedVariable, warnings []string) {
	clean := decodeEscapes(stripComments(css))
	// Split into declarations on ';' and '}' boundaries.
	fields := strings.FieldsFunc(clean, func(r rune) bool {
		return r == ';' || r == '}' || r == '{'
	})
	seen := map[string]bool{}
	for _, f := range fields {
		name, value, ok := strings.Cut(f, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		value = strings.TrimSpace(value)
		if !strings.HasPrefix(name, "--") {
			if name != "" && isDangerous(name+": "+value) {
				warnings = append(warnings, "dangerous property ignored: "+name)
			}
			continue
		}
		if !allowedName(name) {
			rejected = append(rejected, rejectedVariable{Name: name, Value: value, Reason: "name not in allowlist"})
			continue
		}
		if isDangerous(value) {
			rejected = append(rejected, rejectedVariable{Name: name, Value: value, Reason: "dangerous value rejected"})
			continue
		}
		if seen[name] {
			warnings = append(warnings, "duplicate variable in snippet: "+name)
			continue
		}
		seen[name] = true
		vars = append(vars, ImportVariable{Name: name, Value: value, Kind: classifyKind(name)})
	}
	return vars, rejected, warnings
}
