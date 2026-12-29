package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

const maxConfigFileBytes = 1 << 20

var structuredFileSettings = map[string]bool{
	"THINKPIXELAG_RUNTIME_AUTHORITY_CONSTRAINTS": true,
	"THINKPIXELAG_RUNTIME_OPA_ALLOWED_ORIGINS":   true,
	"THINKPIXELAG_RUNTIME_OPA_SECRET_FILES":      true,
}

func applyFile(c *Config, path string) error {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("deployment configuration file must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return errors.New("deployment configuration file cannot be opened")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxConfigFileBytes+1))
	if err != nil || len(raw) > maxConfigFileBytes {
		return errors.New("deployment configuration file cannot be read within the size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if first, err := decoder.Token(); err != nil || first != json.Delim('{') {
		return errors.New("deployment configuration must be a JSON object")
	}
	seen := map[string]bool{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return errors.New("deployment configuration contains invalid JSON")
		}
		name := key.(string)
		envName := envPrefix + strings.ToUpper(name)
		set := publicSettings[envName]
		if set == nil || name != strings.ToLower(strings.TrimPrefix(envName, envPrefix)) {
			return errors.New("deployment configuration contains an unknown or environment-only setting")
		}
		if seen[name] {
			return fmt.Errorf("deployment configuration repeats %s", name)
		}
		seen[name] = true
		var value any
		if err := decoder.Decode(&value); err != nil {
			return errors.New("deployment configuration contains invalid JSON")
		}
		var text string
		switch v := value.(type) {
		case string:
			text = v
		case json.Number:
			text = v.String()
		case bool:
			text = strconv.FormatBool(v)
		case map[string]any, []any:
			if !structuredFileSettings[envName] {
				return fmt.Errorf("deployment configuration %s must have a string, number, or boolean value", name)
			}
			encoded, err := json.Marshal(v)
			if err != nil {
				return fmt.Errorf("deployment configuration %s contains invalid JSON", name)
			}
			text = string(encoded)
		default:
			return fmt.Errorf("deployment configuration %s must have a string, number, or boolean value", name)
		}
		if err := set(c, text); err != nil {
			return fmt.Errorf("deployment configuration %s: %w", name, err)
		}
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
		return errors.New("deployment configuration contains invalid JSON")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("deployment configuration contains trailing data")
	}
	return nil
}
