package cds

import (
	"fmt"
	"net/http"
	"strings"
)

// applyCLICSListQuery applies CLICS 2023-06 multi-value filtering (?ids=a,b, ?<attr>=v1,v2)
// and field projection (?output=id,name) to a slice of CLICS JSON objects.
func applyCLICSListQuery(r *http.Request, items []map[string]interface{}) []map[string]interface{} {
	if r == nil || len(items) == 0 {
		return items
	}
	q := r.URL.Query()
	if len(q) == 0 {
		return items
	}

	// Build attribute filters (ignoring non-filter params like token, strict, output)
	idSet := parseCSVSet(q["ids"])
	outputFields := parseCSVList(q["output"])

	attrFilters := make(map[string]map[string]bool)
	for k, vals := range q {
		switch k {
		case "ids", "output", "token", "strict", "public", "stream", "since_token", "since_id":
			continue
		default:
			attrFilters[k] = parseCSVSet(vals)
		}
	}

	out := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		if len(idSet) > 0 {
			idStr := fmt.Sprintf("%v", item["id"])
			if !idSet[idStr] {
				continue
			}
		}
		matched := true
		for attr, allowed := range attrFilters {
			val, exists := item[attr]
			if !exists {
				matched = false
				break
			}
			if !allowed[fmt.Sprintf("%v", val)] {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		if len(outputFields) > 0 {
			out = append(out, projectFields(item, outputFields))
		} else {
			out = append(out, item)
		}
	}
	return out
}

// applyCLICSItemOutput applies ?output=field1,field2 projection to a single CLICS object.
func applyCLICSItemOutput(r *http.Request, item map[string]interface{}) map[string]interface{} {
	if r == nil || item == nil {
		return item
	}
	fields := parseCSVList(r.URL.Query()["output"])
	if len(fields) == 0 {
		return item
	}
	return projectFields(item, fields)
}

func projectFields(item map[string]interface{}, fields []string) map[string]interface{} {
	proj := make(map[string]interface{}, len(fields))
	for _, f := range fields {
		if v, ok := item[f]; ok {
			proj[f] = v
		}
	}
	return proj
}

func parseCSVSet(vals []string) map[string]bool {
	set := make(map[string]bool)
	for _, raw := range vals {
		for _, part := range strings.Split(raw, ",") {
			if s := strings.TrimSpace(part); s != "" {
				set[s] = true
			}
		}
	}
	return set
}

func parseCSVList(vals []string) []string {
	var out []string
	for _, raw := range vals {
		for _, part := range strings.Split(raw, ",") {
			if s := strings.TrimSpace(part); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}
