package models

import "testing"

func TestRegisterProviderAutoEnableDefaultsOff(t *testing.T) {
	if registerAutoEnableNewModels(nil) {
		t.Error("auto_enable_new_models must default to false for a registered provider")
	}
	on, off := true, false
	if !registerAutoEnableNewModels(&on) {
		t.Error("an explicit true must be kept")
	}
	if registerAutoEnableNewModels(&off) {
		t.Error("an explicit false must be kept")
	}
}
