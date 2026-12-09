package thorlog

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/NextronSystems/jsonlog"
)

func TestUnknownObject_MarshalTextLog(t *testing.T) {
	var object EmbeddedObject
	err := json.Unmarshal([]byte(`{"type":"object from the future","name":"foo","nested":{"b":true,"a":"x"},"list":["y",{"c":"z"}],"null":null,"size":1234567,"ratio":0.5,"checksum":9007199254740993}`), &object)
	if err != nil {
		t.Fatal(err)
	}
	if _, isUnknown := object.Object.(*UnknownObject); !isUnknown {
		t.Fatalf("expected an unknown object, got %T", object.Object)
	}
	want := jsonlog.TextlogEntry{
		{Key: "CHECKSUM", Value: "9007199254740993"},
		{Key: "LIST_1", Value: "y"},
		{Key: "LIST_C_2", Value: "z"},
		{Key: "NAME", Value: "foo"},
		{Key: "NESTED_A", Value: "x"},
		{Key: "NESTED_B", Value: "true"},
		{Key: "RATIO", Value: "0.5"},
		{Key: "SIZE", Value: "1234567"},
	}
	if got := (jsonlog.TextlogFormatter{}).Format(object); !reflect.DeepEqual(got, want) {
		t.Errorf("Format() = %v, want %v", got, want)
	}
}
