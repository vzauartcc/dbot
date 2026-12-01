package telemetry

import (
	"net/url"
	"os"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
)

const (
	defaultAttrCapacity = 5 + 10 // base + typical resource attr count
)

// standardResourceAttributes builds the standard set of resource attributes from config.
func standardResourceAttributes(opts Options) []attribute.KeyValue {
	environment := opts.DeploymentEnvironment

	attributes := make([]attribute.KeyValue, 0, defaultAttrCapacity)
	attributes = append(attributes,
		semconv.ServiceName(serviceName(opts)),
		semconv.ServiceVersion(serviceVersion(opts.AppVersion)),
		semconv.ServiceInstanceID(serviceInstanceID()),
		semconv.DeploymentEnvironmentName(environment),
		attribute.String(legacyDeploymentEnvironmentKey, environment),
	)

	attributeKeys := make([]string, 0, len(opts.ResourceAttributes))
	for key := range opts.ResourceAttributes {
		attributeKeys = append(attributeKeys, key)
	}

	sort.Strings(attributeKeys)

	for _, key := range attributeKeys {
		switch key {
		case string(semconv.ServiceNameKey),
			string(semconv.ServiceVersionKey),
			string(semconv.ServiceInstanceIDKey),
			string(semconv.DeploymentEnvironmentNameKey),
			legacyDeploymentEnvironmentKey:
			continue
		}

		value := opts.ResourceAttributes[key]

		decoded, err := url.PathUnescape(value)
		if err == nil {
			value = decoded
		}

		attributes = append(attributes, attribute.String(key, value))
	}

	return attributes
}

func serviceVersion(version string) string {
	version = strings.TrimSpace(version)
	if version != "" {
		return version
	}

	info, ok := debug.ReadBuildInfo()
	if ok {
		buildVersion := readBuildVersion(info)

		if buildVersion.revision != "" {
			if buildVersion.modified {
				buildVersion.revision += "-dirty"
			}

			return buildVersion.revision
		}

		if info.Main.Version != "" && info.Main.Version != develBuildVersion {
			return info.Main.Version
		}
	}

	return runtime.Version()
}

type buildVersion struct {
	revision string
	modified bool
}

func readBuildVersion(info *debug.BuildInfo) buildVersion {
	var version buildVersion

	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			version.revision = setting.Value
		case "vcs.modified":
			version.modified = setting.Value == "true"
		}
	}

	return version
}

func serviceInstanceID() string {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		return unknownServiceInstanceIdentifier
	}

	return hostname
}

const (
	legacyDeploymentEnvironmentKey   = "deployment.environment"
	unknownServiceInstanceIdentifier = "unknown"
	develBuildVersion                = "(devel)"
)
