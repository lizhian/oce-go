package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

// Overrides are typed JSON values keyed by environment variable name. A null
// in a PATCH removes the override and restores the value read at startup.
type Overrides map[string]json.RawMessage

var ErrSetting = errors.New("无效设置")

type Setting struct {
	Key          string      `json:"key"`
	Group        string      `json:"group"`
	Type         string      `json:"type"`
	Value        any         `json:"value"`
	Mode         string      `json:"mode"`
	Editable     bool        `json:"editable"`
	Overridden   bool        `json:"overridden"`
	Min          json.Number `json:"min,omitempty"`
	Max          json.Number `json:"max,omitempty"`
	ExclusiveMin json.Number `json:"exclusiveMin,omitempty"`
}

type fieldInfo struct {
	Setting
	index []int
	tag   reflect.StructTag
}

// The same catalog drives both the form and the server-side allowlist.
// New fields default to read-only unless explicitly marked live.
var catalog = func() []fieldInfo {
	kinds := map[reflect.Kind]string{
		reflect.Int: "integer", reflect.Float64: "number", reflect.Bool: "boolean", reflect.String: "string",
	}
	var fields []fieldInfo
	var visit func(reflect.Type, []int, string)
	visit = func(t reflect.Type, path []int, group string) {
		for i := range t.NumField() {
			f := t.Field(i)
			tag := f.Tag
			index := slices.Concat(path, f.Index)
			if f.Type.Kind() == reflect.Struct {
				visit(f.Type, index, tag.Get("group"))
				continue
			}
			key := tag.Get("env")
			if key == "" {
				continue
			}
			mode := tag.Get("apply")
			if tag.Get("json") == "-" || strings.HasSuffix(key, "_PROXY") {
				mode = "secret"
			} else if mode == "" {
				mode = "restart"
			}
			fields = append(fields, fieldInfo{Setting: Setting{
				Key: key, Group: group, Type: kinds[f.Type.Kind()], Mode: mode,
				Min: json.Number(tag.Get("ge")), Max: json.Number(tag.Get("le")), ExclusiveMin: json.Number(tag.Get("gt")),
			}, index: index, tag: tag})
		}
	}
	visit(reflect.TypeFor[Config](), nil, "服务与鉴权")
	return fields
}()

func (c Config) PanelSettings(saved Overrides, credentials map[string]any) []Setting {
	result := make([]Setting, 0, len(catalog))
	v := reflect.ValueOf(c)
	for _, f := range catalog {
		s := f.Setting
		s.Value = v.FieldByIndex(f.index).Interface()
		_, s.Overridden = saved[s.Key]
		if value, ok := credentials[s.Key]; ok && s.Mode != "secret" {
			s.Value, s.Mode = value, "credential"
		}
		switch {
		case s.Mode == "secret":
			if s.Value != "" {
				s.Value = "••••••••"
			}
		case s.Key == "LOG_FILE_PATH" && s.Value == "":
			s.Value = filepath.Join(c.Dir, "logs", "oce-go.log")
		case strings.HasSuffix(s.Key, "_ENDPOINT") || strings.HasSuffix(s.Key, "_BASE_URL"):
			// Provider URLs can carry tokens in their query or fragment.
			raw := s.Value.(string)
			if i := strings.IndexAny(raw, "?#"); i >= 0 {
				s.Value = raw[:i] + "…"
			}
		}
		s.Editable = s.Mode == "live"
		result = append(result, s)
	}
	return result
}

func (c Config) ApplySettings(base Config, patch Overrides, credentials map[string]any) (Config, error) {
	dst, defaults := reflect.ValueOf(&c).Elem(), reflect.ValueOf(base)
	matched := 0
	for _, f := range catalog {
		raw, ok := patch[f.Key]
		if !ok {
			continue
		}
		matched++
		if _, locked := credentials[f.Key]; locked || f.Mode != "live" {
			return Config{}, fmt.Errorf("%w：%s 为只读参数", ErrSetting, f.Key)
		}
		field := dst.FieldByIndex(f.index)
		if string(raw) == "null" {
			field.Set(defaults.FieldByIndex(f.index))
			continue
		}
		if err := json.Unmarshal(raw, field.Addr().Interface()); err != nil {
			return Config{}, fmt.Errorf("%w：%s 类型不正确", ErrSetting, f.Key)
		}
		var err error
		switch field.Kind() {
		case reflect.Int:
			err = checkRange(f.tag, float64(field.Int()))
		case reflect.Float64:
			err = checkRange(f.tag, field.Float())
		case reflect.String:
			if strings.TrimSpace(field.String()) == "" {
				err = errors.New("模型名称不能为空")
			}
		}
		if err != nil {
			return Config{}, fmt.Errorf("%w：%s %v", ErrSetting, f.Key, err)
		}
	}
	if matched != len(patch) {
		return Config{}, fmt.Errorf("%w：存在未知参数", ErrSetting)
	}
	return c, nil
}
