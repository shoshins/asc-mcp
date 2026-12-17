package asc

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

const maxMutationJSONDepth = 64

var errMutationJSON = errors.New("request body must be a valid UTF-8 JSON object")

// validateMutationBody rejects ambiguous member names at any depth before a
// write can receive a confirmation token. Keep the original bytes intact:
// no decoder-dependent last-wins interpretation or numeric conversion is sent.
func validateMutationBody(body string) error {
	if !utf8.ValidString(body) {
		return errMutationJSON
	}
	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	start, err := dec.Token()
	if err != nil || start != json.Delim('{') {
		return errMutationJSON
	}
	if err := validateMutationContainer(dec, '{', 1); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errMutationJSON
	}
	return nil
}

func validateMutationContainer(dec *json.Decoder, start json.Delim, depth int) error {
	if depth > maxMutationJSONDepth {
		return errors.New("request body exceeds JSON nesting limit")
	}
	end := json.Delim(']')
	var names map[string]struct{}
	if start == '{' {
		end = '}'
		names = make(map[string]struct{})
	}
	for dec.More() {
		if names != nil {
			token, err := dec.Token()
			name, ok := token.(string)
			if err != nil || !ok {
				return errMutationJSON
			}
			if _, exists := names[name]; exists {
				return errors.New("request body contains a duplicate JSON member")
			}
			names[name] = struct{}{}
		}
		value, err := dec.Token()
		if err != nil {
			return errMutationJSON
		}
		if nested, ok := value.(json.Delim); ok {
			if nested != '{' && nested != '[' {
				return errMutationJSON
			}
			if err := validateMutationContainer(dec, nested, depth+1); err != nil {
				return err
			}
		}
	}
	token, err := dec.Token()
	if err != nil || token != end {
		return errMutationJSON
	}
	return nil
}
