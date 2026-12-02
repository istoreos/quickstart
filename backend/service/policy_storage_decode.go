package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// One bounded disk read before typed decoding. Unknown fields must fail rather
// than disappear when a paired Go writer later serializes a Rust document.
// Callers retain their existing schema/version and domain validations.
func readSharedPolicyFile(path string) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("policy storage is not a regular file")
	}
	if before.Size() > trafficInsightsBudget {
		return nil, errors.New("policy storage byte budget exceeded")
	}
	raw, err := io.ReadAll(io.LimitReader(file, trafficInsightsBudget+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > trafficInsightsBudget {
		return nil, errors.New("policy storage byte budget exceeded")
	}
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	current, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !os.SameFile(before, after) || !os.SameFile(before, current) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return nil, errors.New("policy storage changed during read")
	}
	return raw, nil
}

func decodeSharedPolicyFile(raw []byte, document any) error {
	if len(raw) > trafficInsightsBudget {
		return errors.New("policy storage byte budget exceeded")
	}
	// Streaming token validation needs only keys of active ancestors, never an
	// additional document tree. The byte limit independently bounds strings.
	tokens := json.NewDecoder(bytes.NewReader(raw))
	tokens.UseNumber()
	nodes := 0
	var visit func(int) error
	visit = func(depth int) error {
		nodes++
		if depth > 32 || nodes > 262144 {
			return errors.New("policy JSON budget exceeded")
		}
		token, err := tokens.Token()
		if err != nil {
			return err
		}
		delimiter, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delimiter {
		case '{':
			seen := map[string]bool{}
			for tokens.More() {
				key, err := tokens.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok || len(name) > 1024 || len(seen) >= 4096 || seen[name] {
					return errors.New("policy JSON duplicate key or object budget")
				}
				seen[name] = true
				if err := visit(depth + 1); err != nil {
					return err
				}
			}
			closing, err := tokens.Token()
			if err != nil || closing != json.Delim('}') {
				return errors.New("invalid policy JSON object")
			}
		case '[':
			for tokens.More() {
				if err := visit(depth + 1); err != nil {
					return err
				}
			}
			closing, err := tokens.Token()
			if err != nil || closing != json.Delim(']') {
				return errors.New("invalid policy JSON array")
			}
		default:
			return errors.New("invalid policy JSON delimiter")
		}
		return nil
	}
	if err := visit(0); err != nil {
		return err
	}
	if _, err := tokens.Token(); err != io.EOF {
		return errors.New("trailing policy JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(document); err != nil {
		return fmt.Errorf("unsupported policy storage fields: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("trailing policy JSON")
	}
	return nil
}
