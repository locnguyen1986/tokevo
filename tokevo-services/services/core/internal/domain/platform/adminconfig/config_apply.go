package adminconfig

import (
	"reflect"
	"strconv"
	"strings"
	"time"

	"tokevo/core/internal/config"
)

var durationType = reflect.TypeOf(time.Duration(0))

func applyToConfig(cfg *config.Config, key, value string) {
	if reg, registered := RegistryMap[key]; !registered || !reg.Editable {
		return
	}
	if key == "LOGIN_METHODS" {
		if methods, err := config.ParseLoginMethods(value); err == nil {
			cfg.LoginMethods = methods
		}
		return
	}
	if key == "CLI_COMMAND" {
		if name, err := config.ParseCLICommand(value); err == nil {
			cfg.CLICommand = name
		}
		return
	}
	field, ok := envField(cfg, key)
	if !ok || !field.CanSet() {
		return
	}
	setField(field, value)
}

func envField(cfg *config.Config, key string) (reflect.Value, bool) {
	v := reflect.ValueOf(cfg).Elem()
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("env")
		if tag == "" {
			continue
		}
		name := tag
		if comma := strings.IndexByte(tag, ','); comma >= 0 {
			name = tag[:comma]
		}
		if name == key {
			return v.Field(i), true
		}
	}
	return reflect.Value{}, false
}

func setField(field reflect.Value, value string) {
	switch field.Kind() {
	case reflect.String:
		field.SetString(strings.TrimSpace(value))
	case reflect.Bool:
		if b, err := strconv.ParseBool(strings.TrimSpace(value)); err == nil {
			field.SetBool(b)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if field.Type() == durationType {
			if d, err := time.ParseDuration(strings.TrimSpace(value)); err == nil {
				field.SetInt(int64(d))
			}
			return
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil {
			field.SetInt(n)
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if n, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64); err == nil {
			field.SetUint(n)
		}
	case reflect.Float32:
		if f, err := strconv.ParseFloat(strings.TrimSpace(value), 32); err == nil {
			field.SetFloat(f)
		}
	case reflect.Float64:
		if f, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
			field.SetFloat(f)
		}
	case reflect.Slice:
		if field.Type().Elem().Kind() == reflect.String {
			field.Set(reflect.ValueOf(splitCSV(value)))
		}
	default:
	}
}

func splitCSV(value string) []string {
	raw := strings.Split(value, ",")
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
