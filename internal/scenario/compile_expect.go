package scenario

import (
	"regexp"
	"sort"
)

// compileExpectations converts an expect block into status codes and
// assertions. Status expectations are only valid for HTTP-ish protocols.
func (b *builder) compileExpectations(ye *yamlExpect, line int, allowedStatus bool) ([]int, []Assertion) {
	if ye == nil {
		return nil, nil
	}
	var status []int
	if len(ye.Status) > 0 {
		if !allowedStatus {
			b.errf(line, "expect.status is only supported for http/clickhouse endpoints")
		} else {
			for _, code := range ye.Status {
				if !statusCodes[code] {
					b.errf(line, "invalid expected status %d", code)
				}
				status = append(status, code)
			}
		}
	}
	var assertions []Assertion
	if ye.BodyContains != "" {
		assertions = append(assertions, Assertion{Kind: AssertBodyContains, Value: ye.BodyContains})
	}
	jsonKeys := make([]string, 0, len(ye.JSON))
	for k := range ye.JSON {
		jsonKeys = append(jsonKeys, k)
	}
	sort.Strings(jsonKeys)
	for _, k := range jsonKeys {
		assertions = append(assertions, Assertion{Kind: AssertJSONEquals, Path: k, Value: anyToString(ye.JSON[k])})
	}
	if len(assertions) > maxAssertions {
		b.errf(line, "too many assertions (max %d)", maxAssertions)
	}
	return status, assertions
}

// compileExtractors converts an extract block into ordered extractors.
func (b *builder) compileExtractors(extract map[string]*yamlExtract, line int, allowedHeader bool) []Extractor {
	if len(extract) > maxExtractCount {
		b.errf(line, "too many extractors (max %d)", maxExtractCount)
	}
	names := make([]string, 0, len(extract))
	for name := range extract {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Extractor, 0, len(names))
	for _, name := range names {
		ye := extract[name]
		if ye == nil {
			continue
		}
		if !varNameRe.MatchString(name) {
			b.errf(line, "invalid extract name %q", name)
			continue
		}
		kind, expr := classifyExtract(ye)
		if kind == "" {
			b.errf(line, "extract %q must set exactly one of json/header/regex", name)
			continue
		}
		if kind == ExtractHeader && !allowedHeader {
			b.errf(line, "extract %q: header extraction is only supported for http/clickhouse endpoints", name)
			continue
		}
		ex := Extractor{Name: name, Kind: kind, Expr: expr, Group: ye.Group, Required: true}
		if ye.Required != nil {
			ex.Required = *ye.Required
		}
		if kind == ExtractRegex {
			re, err := regexp.Compile(expr)
			if err != nil {
				b.errf(line, "extract %q regex: %v", name, err)
				continue
			}
			ex.Regex = re
		}
		out = append(out, ex)
	}
	return out
}
