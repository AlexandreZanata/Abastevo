package apicontract

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"unsafe"

	"github.com/getkin/kin-openapi/openapi3"
)

// cloneDocument copies a loaded contract, keeping which references share a
// value. Reading the whole contract again costs seconds under the race
// detector, and the drift tests need hundreds of private copies.
func cloneDocument(document *openapi3.T) *openapi3.T {
	c := cloner{seen: map[seenKey]reflect.Value{}}
	return c.clone(reflect.ValueOf(document)).Interface().(*openapi3.T)
}

type seenKey struct {
	pointer unsafe.Pointer
	kind    reflect.Type
}

type cloner struct{ seen map[seenKey]reflect.Value }

func (c cloner) clone(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		key := seenKey{v.UnsafePointer(), v.Type()}
		if done, ok := c.seen[key]; ok {
			return done
		}
		out := reflect.New(v.Type().Elem())
		c.seen[key] = out
		c.into(out.Elem(), v.Elem())
		return out
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		out := reflect.New(v.Type()).Elem()
		out.Set(c.clone(v.Elem()))
		return out
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		key := seenKey{v.UnsafePointer(), v.Type()}
		if done, ok := c.seen[key]; ok {
			return done
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		c.seen[key] = out
		for item := v.MapRange(); item.Next(); {
			out.SetMapIndex(item.Key(), c.clone(item.Value()))
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(c.clone(v.Index(i)))
		}
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		if !v.CanAddr() {
			addressable := reflect.New(v.Type()).Elem()
			addressable.Set(v)
			v = addressable
		}
		c.into(out, v)
		return out
	default:
		return v
	}
}

// into copies an addressable value field by field. The library keeps part of
// the contract in unexported fields, which only an address reaches.
func (c cloner) into(out, v reflect.Value) {
	if v.Kind() != reflect.Struct {
		out.Set(c.clone(v))
		return
	}
	for i := range v.NumField() {
		source, target := v.Field(i), out.Field(i)
		if !v.Type().Field(i).IsExported() {
			source = reflect.NewAt(source.Type(), source.Addr().UnsafePointer()).Elem()
			target = reflect.NewAt(target.Type(), target.Addr().UnsafePointer()).Elem()
		}
		target.Set(c.clone(source))
	}
}

func TestClonedContractIsEqualAndIndependent(t *testing.T) {
	original := loadSpec(t)
	want, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	copied := cloneDocument(original)
	if got, err := json.Marshal(copied); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("the copy differs from the contract: %v", err)
	}
	// A reference still points at the shared schema of its own document.
	response := copied.Paths.Value("/v1/admin/session").Get.Responses.Status(200).Value.Content["application/json"].Schema
	if response.Value != copied.Components.Schemas["AdminSessionResponse"].Value || response.Value == original.Components.Schemas["AdminSessionResponse"].Value {
		t.Fatal("the copy lost its shared references")
	}
	copied.Paths.Delete("/v1/admin/session")
	copied.Components.Schemas["AdminSessionResponse"].Value.Required = nil
	if got, err := json.Marshal(original); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("a change of the copy reached the contract: %v", err)
	}
}
