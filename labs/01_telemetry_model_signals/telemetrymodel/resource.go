package telemetrymodel

import (
	"errors"
	"fmt"
	"strings"
)

var (
	ErrEmptyServiceName     = errors.New("resource service name cannot be empty")
	ErrEmptyInstanceID      = errors.New("resource instance ID cannot be empty")
	ErrEmptyEnvironment     = errors.New("resource environment cannot be empty")
	ErrUninitializedResource = errors.New("resource is uninitialized")
)

// Resource represents the immutable entity producing telemetry signals.
// Fields are unexported to forbid ambiguous or partial initialization.
type Resource struct {
	serviceName     string
	serviceNamespace string
	serviceVersion  string
	instanceID      string
	environment     string
	attributes      AttributeMap
	initialized     bool
}

// NewResource enforces unambiguous identity via constructor constraints.
func NewResource(
	serviceName string,
	serviceNamespace string,
	serviceVersion string,
	instanceID string,
	environment string,
	attrs ...Attribute,
) (Resource, error) {
	serviceName = strings.TrimSpace(serviceName)
	if serviceName == "" {
		return Resource{}, ErrEmptyServiceName
	}
	instanceID = strings.TrimSpace(instanceID)
	if instanceID == "" {
		return Resource{}, ErrEmptyInstanceID
	}
	environment = strings.TrimSpace(environment)
	if environment == "" {
		return Resource{}, ErrEmptyEnvironment
	}

	attrMap := AttributesToMap(attrs)

	return Resource{
		serviceName:      serviceName,
		serviceNamespace: strings.TrimSpace(serviceNamespace),
		serviceVersion:   strings.TrimSpace(serviceVersion),
		instanceID:       instanceID,
		environment:      environment,
		attributes:       attrMap,
		initialized:      true,
	}, nil
}

func MustResource(
	serviceName string,
	serviceNamespace string,
	serviceVersion string,
	instanceID string,
	environment string,
	attrs ...Attribute,
) Resource {
	r, err := NewResource(serviceName, serviceNamespace, serviceVersion, instanceID, environment, attrs...)
	if err != nil {
		panic(err)
	}
	return r
}

func (r Resource) IsValid() bool {
	return r.initialized && r.serviceName != "" && r.instanceID != "" && r.environment != ""
}

func (r Resource) ServiceName() string {
	return r.serviceName
}

func (r Resource) ServiceNamespace() string {
	return r.serviceNamespace
}

func (r Resource) ServiceVersion() string {
	return r.serviceVersion
}

func (r Resource) InstanceID() string {
	return r.instanceID
}

func (r Resource) Environment() string {
	return r.environment
}

func (r Resource) Attributes() AttributeMap {
	copied := make(AttributeMap, len(r.attributes))
	for k, v := range r.attributes {
		copied[k] = v
	}
	return copied
}

func (r Resource) Identity() string {
	if !r.IsValid() {
		return "<invalid-resource>"
	}
	ns := ""
	if r.serviceNamespace != "" {
		ns = r.serviceNamespace + "/"
	}
	return fmt.Sprintf("%s%s[%s]@%s (v=%s)", ns, r.serviceName, r.instanceID, r.environment, r.serviceVersion)
}
