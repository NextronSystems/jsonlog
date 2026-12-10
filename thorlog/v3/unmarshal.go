package thorlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/NextronSystems/jsonlog"
)

var ErrNoLogObject = errors.New("JSON does not contain a log object")

// UnknownObject is a log object that is not known to the parser.
type UnknownObject struct {
	jsonlog.ObjectHeader
	// Data contains the object's fields, except for the type, which is part of the header.
	Data map[string]any
}

func (UnknownObject) observed() {}

func (u *UnknownObject) UnmarshalJSON(data []byte) error {
	var details map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	err := decoder.Decode(&details)
	if err != nil {
		return err
	}
	delete(details, "type")
	u.Data = details
	err = json.Unmarshal(data, &u.ObjectHeader)
	if err != nil {
		return err
	}
	return nil
}

// MarshalTextLog implements jsonlog.TextlogMarshaler. Since the object's fields are not known,
// it flattens the JSON data instead: nested objects are prefixed with their key, list elements
// are suffixed with their (one-based) index. Fields are sorted by key.
func (u UnknownObject) MarshalTextLog(f jsonlog.TextlogFormatter) jsonlog.TextlogEntry {
	return marshalUnknownJsonValue(f, "", u.Data)
}

var _ jsonlog.TextlogMarshaler = UnknownObject{}

func marshalUnknownJsonValue(f jsonlog.TextlogFormatter, k string, v any) jsonlog.TextlogEntry {
	var fields jsonlog.TextlogEntry
	switch value := v.(type) {
	case nil:
		// JSON null, nothing to log
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			fields = append(fields, marshalUnknownJsonValue(f, jsonlog.ConcatTextLabels(k, key), value[key])...)
		}
	case []any:
		for i, subvalue := range value {
			for _, subfield := range marshalUnknownJsonValue(f, k, subvalue) {
				fields = append(fields, jsonlog.TextlogValuePair{
					Key:   jsonlog.ConcatTextLabels(subfield.Key, strconv.Itoa(i+1)),
					Value: subfield.Value,
				})
			}
		}
	case json.Number:
		numberValue := parseJsonNumber(value)
		if f.FormatValue != nil {
			return jsonlog.TextlogEntry{{Key: k, Value: f.FormatValue(numberValue, nil)}}
		}
		return jsonlog.TextlogEntry{{Key: k, Value: fmt.Sprint(numberValue)}}
	default:
		var formattedValue string
		if f.FormatValue != nil {
			formattedValue = f.FormatValue(value, nil)
		} else {
			formattedValue = fmt.Sprint(value)
		}
		fields = append(fields, jsonlog.TextlogValuePair{
			Key:   k,
			Value: formattedValue,
		})
	}
	return fields
}

// parseJsonNumber attempts to parse a JSON number into an int64 or float64.
// If the number cannot be parsed as either, it returns the original number as a string.
func parseJsonNumber(value json.Number) any {
	if !strings.ContainsAny(value.String(), ".eE") {
		// No decimal point or exponent, try to parse as int64
		if intValue, err := value.Int64(); err == nil {
			return intValue
		}
		return value.String()
	} else {
		if floatValue, err := value.Float64(); err == nil {
			return floatValue
		}
		return value.String()
	}
}

// EmbeddedObject is a utility type for unmarshalling THOR log objects from JSON.
type EmbeddedObject struct {
	jsonlog.Object
}

func (e *EmbeddedObject) UnmarshalJSON(data []byte) error {
	var details map[string]any
	err := json.Unmarshal(data, &details)
	if err != nil {
		return err
	}
	if details == nil {
		return nil
	}
	objectType, exists := details["type"]
	if !exists {
		return ErrNoLogObject
	}
	objectTypeString, isString := objectType.(string)
	if !isString {
		return ErrNoLogObject
	}

	objectBlank := LogObjectTypes[objectTypeString]
	var object jsonlog.Object
	if objectBlank == nil { // Unknown object type, use UnknownObject to preserve the data
		object = &UnknownObject{}
	} else { // Create a new instance of the known object type to unmarshal into
		object = reflect.New(reflect.TypeOf(objectBlank).Elem()).Interface().(jsonlog.Object)
	}

	err = json.Unmarshal(data, object)
	if err != nil {
		return err
	}
	e.Object = object
	return nil
}
