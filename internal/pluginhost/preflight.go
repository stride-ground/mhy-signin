package pluginhost

import (
	"encoding/json"

	"github.com/stride-ground/mhy-signin/pluginapi"
)

const (
	PreflightSeamless       = "seamless"
	PreflightAutoMigrate    = "auto_migrate"
	PreflightReauthRequired = "reauth_required"
)

type CredentialFacts struct {
	Schema      string
	HasCNCookie bool
	HasSToken   bool
	HasOSCookie bool
	HasMID      bool
	DeviceJSON  string
}

func BuiltinBBSManifest() pluginapi.Manifest {
	m := pluginapi.Manifest{CredentialSchema: "mhy.appbbs.v2", CredentialRequires: []string{"cn_cookie", "device"}}
	m.Reauth = &pluginapi.ManifestReauth{CompatibleFrom: []string{"mhy.appbbs.v2"}}
	return m
}

func schemaCompatible(schema string, values []string) bool {
	for _, value := range values {
		if schema == value {
			return true
		}
	}
	return false
}

func deviceFacts(deviceJSON string) (hasDevice, hasDeviceFP bool) {
	var device map[string]any
	if json.Unmarshal([]byte(deviceJSON), &device) != nil || device == nil {
		return false, false
	}
	fp, _ := device["fp"].(string)
	return true, fp != ""
}

func credentialSatisfied(name string, facts CredentialFacts) bool {
	hasDevice, hasDeviceFP := deviceFacts(facts.DeviceJSON)
	switch name {
	case "cn_cookie":
		return facts.HasCNCookie
	case "stoken":
		return facts.HasSToken
	case "os_cookie":
		return facts.HasOSCookie
	case "mid":
		return facts.HasMID
	case "device":
		return hasDevice
	case "device_fp":
		return hasDeviceFP
	default:
		return false
	}
}

func EvaluateCredentialCompatibility(manifest pluginapi.Manifest, facts CredentialFacts) (string, []string) {
	schema := facts.Schema
	if schema == "" {
		schema = "mhy.appbbs.v2"
	}
	tier := PreflightReauthRequired
	if schema == manifest.CredentialSchema {
		tier = PreflightSeamless
	} else if manifest.Reauth != nil && schemaCompatible(schema, manifest.Reauth.CompatibleFrom) {
		tier = PreflightSeamless
	} else if manifest.Reauth != nil {
		for _, migration := range manifest.Reauth.AutoMigrate {
			if schema == migration.From {
				tier = PreflightAutoMigrate
				break
			}
		}
	}
	missing := []string{}
	for _, required := range manifest.CredentialRequires {
		if !credentialSatisfied(required, facts) {
			missing = append(missing, required)
		}
	}
	if len(missing) > 0 {
		tier = PreflightReauthRequired
	}
	return tier, missing
}
