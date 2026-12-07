package api

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/oapi-codegen/runtime"
)

type pathParam struct {
	name   string
	value  any
	typ    string
	format string
}

func buildPath(format string, params ...pathParam) (string, error) {
	args := make([]any, len(params))
	for i, p := range params {
		s, err := runtime.StyleParamWithOptions("simple", false, p.name, p.value, runtime.StyleParamOptions{
			ParamLocation: runtime.ParamLocationPath, Type: p.typ, Format: p.format,
		})
		if err != nil {
			return "", err
		}
		args[i] = s
	}
	return fmt.Sprintf(format, args...), nil
}

// queryBuilder accumulates styled query fragments. Styled values must not be
// round-tripped through url.Values: form/explode=false arrays rely on literal
// commas as delimiters. Fragments are emitted sorted by name, like
// url.Values.Encode, so URLs don't depend on spec parameter order.
type queryBuilder struct {
	frags []string
	err   error
}

func (q *queryBuilder) add(style string, explode bool, name string, value any, typ, format string) {
	if q.err != nil {
		return
	}
	if rv := reflect.ValueOf(value); rv.Kind() == reflect.Pointer && rv.IsNil() {
		return
	}
	frag, err := runtime.StyleParamWithOptions(style, explode, name, value, runtime.StyleParamOptions{
		ParamLocation: runtime.ParamLocationQuery, Type: typ, Format: format,
	})
	if err != nil {
		q.err = err
		return
	}
	q.frags = append(q.frags, frag)
}

func paramName(frag string) string {
	name, _, _ := strings.Cut(frag, "=")
	return name
}

func (q *queryBuilder) appendTo(path string) (string, error) {
	if q.err != nil || len(q.frags) == 0 {
		return path, q.err
	}
	sort.SliceStable(q.frags, func(i, j int) bool {
		return paramName(q.frags[i]) < paramName(q.frags[j])
	})
	return path + "?" + strings.Join(q.frags, "&"), nil
}
