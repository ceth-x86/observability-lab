package telemetrymodel

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrEmptyAttributeKey = errors.New("attribute key cannot be empty")
)

type ValueType int

const (
	TypeString ValueType = iota + 1
	TypeInt64
	TypeFloat64
	TypeBool
	TypeStringSlice
)

func (t ValueType) String() string {
	switch t {
	case TypeString:
		return "STRING"
	case TypeInt64:
		return "INT64"
	case TypeFloat64:
		return "FLOAT64"
	case TypeBool:
		return "BOOL"
	case TypeStringSlice:
		return "STRING_SLICE"
	default:
		return "UNKNOWN"
	}
}

type Value struct {
	valType     ValueType
	stringValue string
	int64Value   int64
	float64Value float64
	boolValue   bool
	sliceValue  []string
}

func StringValue(v string) Value {
	return Value{valType: TypeString, stringValue: v}
}

func Int64Value(v int64) Value {
	return Value{valType: TypeInt64, int64Value: v}
}

func Float64Value(v float64) Value {
	return Value{valType: TypeFloat64, float64Value: v}
}

func BoolValue(v bool) Value {
	return Value{valType: TypeBool, boolValue: v}
}

func StringSliceValue(v []string) Value {
	copied := make([]string, len(v))
	copy(copied, v)
	return Value{valType: TypeStringSlice, sliceValue: copied}
}

func (v Value) Type() ValueType {
	return v.valType
}

func (v Value) AsString() string {
	return v.stringValue
}

func (v Value) AsInt64() int64 {
	return v.int64Value
}

func (v Value) AsFloat64() float64 {
	return v.float64Value
}

func (v Value) AsBool() bool {
	return v.boolValue
}

func (v Value) AsStringSlice() []string {
	copied := make([]string, len(v.sliceValue))
	copy(copied, v.sliceValue)
	return copied
}

func (v Value) Interface() any {
	switch v.valType {
	case TypeString:
		return v.stringValue
	case TypeInt64:
		return v.int64Value
	case TypeFloat64:
		return v.float64Value
	case TypeBool:
		return v.boolValue
	case TypeStringSlice:
		return v.AsStringSlice()
	default:
		return nil
	}
}

func (v Value) String() string {
	switch v.valType {
	case TypeString:
		return v.stringValue
	case TypeInt64:
		return fmt.Sprintf("%d", v.int64Value)
	case TypeFloat64:
		return fmt.Sprintf("%f", v.float64Value)
	case TypeBool:
		return fmt.Sprintf("%t", v.boolValue)
	case TypeStringSlice:
		return fmt.Sprintf("%v", v.sliceValue)
	default:
		return "<empty>"
	}
}

type Attribute struct {
	key   string
	value Value
}

func NewAttribute(key string, value Value) (Attribute, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return Attribute{}, ErrEmptyAttributeKey
	}
	return Attribute{
		key:   key,
		value: value,
	}, nil
}

func MustAttribute(key string, value Value) Attribute {
	attr, err := NewAttribute(key, value)
	if err != nil {
		panic(err)
	}
	return attr
}

func StringAttr(key, val string) Attribute {
	return MustAttribute(key, StringValue(val))
}

func Int64Attr(key string, val int64) Attribute {
	return MustAttribute(key, Int64Value(val))
}

func Float64Attr(key string, val float64) Attribute {
	return MustAttribute(key, Float64Value(val))
}

func BoolAttr(key string, val bool) Attribute {
	return MustAttribute(key, BoolValue(val))
}

func (a Attribute) Key() string {
	return a.key
}

func (a Attribute) Value() Value {
	return a.value
}

func (a Attribute) String() string {
	return fmt.Sprintf("%s=%s", a.key, a.value.String())
}

type AttributeMap map[string]Value

func AttributesToMap(attrs []Attribute) AttributeMap {
	m := make(AttributeMap, len(attrs))
	for _, a := range attrs {
		m[a.key] = a.value
	}
	return m
}

func (v Value) MarshalJSON() ([]byte, error) {
	return json.Marshal(v.Interface())
}

func (m AttributeMap) MarshalJSON() ([]byte, error) {
	raw := make(map[string]any, len(m))
	for k, v := range m {
		raw[k] = v.Interface()
	}
	return json.Marshal(raw)
}
