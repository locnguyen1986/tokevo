package adminconfig

import (
	"sort"

	"tokevo/contract/configenv"
)

type keyClass string

const (
	classExcluded keyClass = "excluded"
	classHidden   keyClass = "hidden"
	classReadOnly keyClass = "readonly"
	classEditable keyClass = "editable"
)

func classifyCore(key string) keyClass {
	if editableExceptions[key] {
		return classEditable
	}
	if hiddenNames[key] {
		return classHidden
	}
	if readonlyNames[key] {
		return classReadOnly
	}
	if hasAnyPrefix(key, hiddenPrefixes) {
		return classHidden
	}
	if hasAnyPrefix(key, readonlyPrefixes) {
		return classReadOnly
	}
	return classEditable
}

func buildRegistry() (editable, readOnly []RegistryEntry) {
	cat := configenv.ReadCatalog()

	forbidden := make(map[string]map[string]bool, len(cat.Forbidden))
	for svc, keys := range cat.Forbidden {
		m := make(map[string]bool, len(keys))
		for _, k := range keys {
			m[k] = true
		}
		forbidden[svc] = m
	}
	retired := make(map[string]bool, len(RetiredKeys))
	for _, k := range RetiredKeys {
		retired[k] = true
	}

	for _, e := range cat.Entries {
		if e.Sensitive || forbidden[e.Service][e.Key] {
			continue
		}
		if e.Service == "core" && retired[e.Key] {
			continue
		}

		def := ""
		if e.Default != nil {
			def = *e.Default
		}
		entry := RegistryEntry{
			ConfigKey:    e.Key,
			RuntimeName:  e.Runtime,
			Service:      e.Service,
			Category:     deriveCategory(e.Key),
			ValueType:    e.Type,
			DefaultValue: def,
		}
		if ov, ok := overlay[e.Key]; ok && e.Service == "core" {
			if ov.Category != "" {
				entry.Category = ov.Category
			}
			entry.Description = ov.Description
			entry.Options = ov.Options
			entry.Validate = ov.Validate
		}

		if e.Service != "core" {
			entry.ConfigKey = e.Runtime
			pe, editablePeer := peerEditable[e.Runtime]
			if !editablePeer {
				readOnly = append(readOnly, entry)
				continue
			}
			if pe.Category != "" {
				entry.Category = pe.Category
			}
			entry.Description = pe.Description
			entry.Options = pe.Options
			entry.Validate = pe.Validate
			entry.Editable = true
			entry.Reload = pe.Reload
			editable = append(editable, entry)
			continue
		}

		switch classifyCore(e.Key) {
		case classHidden:
			continue
		case classReadOnly:
			entry.MaskDisplay = maskedDisplay[e.Key]
			readOnly = append(readOnly, entry)
		case classEditable:
			entry.Editable = true
			entry.Reload = ReloadRestart
			if hotKeys[e.Key] {
				entry.Reload = ReloadHot
			}
			editable = append(editable, entry)
		default:
		}
	}

	byKey := func(list []RegistryEntry) func(i, j int) bool {
		return func(i, j int) bool {
			a, b := list[i], list[j]
			if a.Service != b.Service {
				if a.Service == "core" {
					return true
				}
				if b.Service == "core" {
					return false
				}
				return a.Service < b.Service
			}
			if a.Category != b.Category {
				return a.Category < b.Category
			}
			return a.ConfigKey < b.ConfigKey
		}
	}
	sort.Slice(editable, byKey(editable))
	sort.Slice(readOnly, byKey(readOnly))
	return editable, readOnly
}
