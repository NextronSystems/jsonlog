// Package clone creates deep copies of log objects without breaking the
// references (jsonlog.Reference) within them.
package clone

import (
	"reflect"
	"sort"
	"unsafe"

	"github.com/NextronSystems/jsonlog"
)

// Clone returns a deep copy of value.
//
// value itself is not changed. References (jsonlog.Reference) in the copy point into the copy.
// Fields that are not exported are copied shallowly.
//
// It panics if value contains a reference
//   - whose base or pointed field is not part of value,
//   - whose base or pointed field lies in memory reachable via multiple pointers, because it is
//     then unclear which of the copies the reference belongs to, or
//   - that is not stored as a *jsonlog.Reference.
func Clone[T any](value T) T {
	c := cloner{
		pointers: map[copiedPointer]reflect.Value{},
	}
	var copied T
	c.copyUnrebased(reflect.ValueOf(&copied).Elem(), reflect.ValueOf(&value).Elem())
	c.rebaseReferences()
	return copied
}

// cloner creates a deep copy of a value.
type cloner struct {
	// pointers maps the pointers, maps and slices that were already copied to their copies.
	// It keeps values that are referenced more than once (including cyclically)
	// referenced only once in the copy as well.
	pointers map[copiedPointer]reflect.Value
	// regions lists the memory that was copied, see rebaseReferences.
	regions []copiedRegion
	// references lists the copied references that still point into the original.
	references []*jsonlog.Reference
}

// copiedPointer identifies a pointer, map or slice. The type is required because a pointer
// to a struct and a pointer to its first field have the same address.
type copiedPointer struct {
	address unsafe.Pointer
	typ     reflect.Type
	// length is the length of a slice, because slices of different lengths can start at
	// the same address. It is 0 for pointers and maps.
	length int
}

// copiedRegion describes memory that was copied to another location.
type copiedRegion struct {
	// original is the start of the memory that was copied.
	original unsafe.Pointer
	// size is the size of the memory block that was copied.
	size uintptr
	// copy is the start of the memory that was copied to.
	// it has the same size as original.
	copy unsafe.Pointer
}

var referenceType = reflect.TypeOf((*jsonlog.Reference)(nil)).Elem()

// copyUnrebased writes a deep copy of original to copied, in which the references
// (jsonlog.Reference) still point into the original.
//
// copied must be settable. The copy is written in place because the references in it are
// rebased at their final location, which must therefore be known when they are copied.
//
// rebaseReferences must be called once the whole value is copied to make them point into the copy.
func (c *cloner) copyUnrebased(copied, original reflect.Value) {
	switch original.Kind() {
	case reflect.Pointer:
		if original.IsNil() {
			copied.Set(original)
			return
		}
		key := copiedPointer{address: original.UnsafePointer(), typ: original.Type()}
		if known, ok := c.pointers[key]; ok {
			copied.Set(known)
			return
		}
		target := reflect.New(original.Type().Elem())
		pointer := target.Convert(original.Type())
		c.pointers[key] = pointer
		c.regions = append(c.regions, copiedRegion{original.UnsafePointer(), original.Type().Elem().Size(), target.UnsafePointer()})
		if original.Type().Elem() == referenceType { // Do not recurse into references, they are copied as-is and rebased later
			target.Elem().Set(original.Elem())
			c.references = append(c.references, target.Interface().(*jsonlog.Reference))
		} else {
			c.copyUnrebased(target.Elem(), original.Elem())
		}
		copied.Set(pointer)
	case reflect.Map:
		if original.IsNil() {
			copied.Set(original)
			return
		}
		key := copiedPointer{address: original.UnsafePointer(), typ: original.Type()}
		if known, ok := c.pointers[key]; ok {
			copied.Set(known)
			return
		}
		entries := reflect.MakeMapWithSize(original.Type(), original.Len())
		c.pointers[key] = entries
		iter := original.MapRange()
		for iter.Next() {
			entries.SetMapIndex(c.copyDetached(iter.Key()), c.copyDetached(iter.Value()))
		}
		copied.Set(entries)
	case reflect.Slice:
		if original.IsNil() {
			copied.Set(original)
			return
		}
		length := original.Len()
		if length == 0 { // Has no memory that could be shared or referenced
			copied.Set(reflect.MakeSlice(original.Type(), 0, 0))
			return
		}
		key := copiedPointer{address: original.UnsafePointer(), typ: original.Type(), length: length}
		if known, ok := c.pointers[key]; ok {
			copied.Set(known)
			return
		}
		elements := reflect.MakeSlice(original.Type(), length, length)
		c.pointers[key] = elements
		c.regions = append(c.regions, copiedRegion{original.UnsafePointer(), uintptr(length) * original.Type().Elem().Size(), elements.UnsafePointer()})
		switch original.Type().Elem().Kind() {
		case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Array, reflect.Struct, reflect.Interface:
			for i := 0; i < length; i++ {
				c.copyUnrebased(elements.Index(i), original.Index(i))
			}
		default:
			reflect.Copy(elements, original) // Nothing to copy deeply, e.g. in binary data
		}
		copied.Set(elements)
	case reflect.Array:
		for i := 0; i < original.Len(); i++ {
			c.copyUnrebased(copied.Index(i), original.Index(i))
		}
	case reflect.Struct:
		if original.Type() == referenceType {
			panic("references must be stored as *jsonlog.Reference")
		}
		copied.Set(original) // Also copies the fields that are not exported, which are left as they are

		for i := 0; i < original.NumField(); i++ {
			if !original.Type().Field(i).IsExported() {
				continue
			}
			c.copyUnrebased(copied.Field(i), original.Field(i))
		}
	case reflect.Interface:
		if original.IsNil() {
			copied.Set(original)
			return
		}
		copied.Set(c.copyDetached(original.Elem()))
	default:
		copied.Set(original)
	}
}

// copyDetached returns a deep copy of a value whose final location cannot be written in place:
// a map key, a map value or the content of an interface. See copyUnrebased.
func (c *cloner) copyDetached(original reflect.Value) reflect.Value {
	copied := reflect.New(original.Type()).Elem()
	c.copyUnrebased(copied, original)
	return copied
}

// rebaseReferences makes the references copied by copyUnrebased point into the copy.
//
// A reference consists of a pointer to its base object and a pointer to a field within that object.
// Neither can be copied on its own: both are part of the value that was copied, so their copies are
// the corresponding locations in its copy. They are therefore looked up in the regions that were copied.
//
// It panics if the base or the pointed field of a reference is not part of the copied value,
// or if it lies in several copied regions.
func (c *cloner) rebaseReferences() {
	if len(c.references) == 0 { // No references to rebase, so nothing to do
		return
	}

	index := newRegionIndex(c.regions)
	defer index.Close()
	for _, reference := range c.references {
		base, field := reflect.ValueOf(reference.Base), reflect.ValueOf(reference.PointedField)
		if !isSetPointer(base) || !isSetPointer(field) {
			panic("reference base and pointed field must be set pointers")
		}
		baseRegion := index.find(base)
		if baseRegion < 0 {
			panic("base of a reference is not part of the cloned value")
		}
		fieldRegion := index.find(field)
		if fieldRegion < 0 {
			// The field is not part of the cloned data
			panic("pointed field of a reference is not part of the cloned value")
		}
		reference.Base = index.copied(base, baseRegion).Interface()
		reference.PointedField = index.copied(field, fieldRegion).Interface()
	}
}

// isSetPointer reports whether value is a pointer that points to something.
func isSetPointer(value reflect.Value) bool {
	return value.Kind() == reflect.Pointer && !value.IsNil()
}

// regionIndex finds the copied region that contains an address without checking every region.
//
// Regions can overlap (e.g. byte slices that share a part of their backing array),
// so the regions that contain an address are not necessarily adjacent when sorted.
type regionIndex struct {
	regions []copiedRegion
	// byStart lists the indices into regions, sorted by the start address of the region.
	byStart []int
	// maxEnd[i] is the highest end address of the regions byStart[0] to byStart[i].
	// No region up to byStart[i] contains an address at or above it.
	maxEnd []uintptr
	// pinner keeps the original regions pinned so that the garbage collector does not move them.
	pinner pinner
}

// newRegionIndex creates an index of the given regions. It must be closed after use.
func newRegionIndex(regions []copiedRegion) *regionIndex {
	index := &regionIndex{
		regions: regions,
		byStart: make([]int, len(regions)),
		maxEnd:  make([]uintptr, len(regions)),
	}
	// Pin the original regions so that the garbage collector does not move them.
	// Otherwise their addresses could change,
	// which would break the ordering of byStart and the maxEnd values.
	//
	// This is future-proofing: the Go garbage collector today (Go 1.27) does not move heap objects,
	// but Go does not guarantee this.
	for _, region := range regions {
		index.pinner.Pin(region.original)
	}
	for i := range index.byStart {
		index.byStart[i] = i
	}
	sort.Slice(index.byStart, func(i, j int) bool {
		return uintptr(regions[index.byStart[i]].original) < uintptr(regions[index.byStart[j]].original)
	})
	var maxEnd uintptr
	for i, region := range index.byStart {
		if end := uintptr(regions[region].original) + regions[region].size; end > maxEnd {
			maxEnd = end
		}
		index.maxEnd[i] = maxEnd
	}
	return index
}

// Close releases the regions that were pinned for the index.
func (r *regionIndex) Close() {
	r.pinner.Unpin()
}

// find returns the index of the region that contains everything the given pointer into the original
// points to, or -1 if there is none.
//
// It panics if several regions contain it: each of them has its own copy,
// and the addresses alone do not tell which of these copies the pointer belongs to.
func (r *regionIndex) find(pointer reflect.Value) int {
	address := uintptr(pointer.UnsafePointer())
	end := address + pointer.Type().Elem().Size()
	contains := func(region int) bool {
		start := uintptr(r.regions[region].original)
		regionEnd := start + r.regions[region].size
		// A region that only covers the start of the pointee (e.g. the first field of a struct)
		// has a copy that is too small for it.
		return start <= address && address < regionEnd && end <= regionEnd
	}
	// Only regions that start at or before the address can contain it
	candidates := sort.Search(len(r.byStart), func(i int) bool {
		return uintptr(r.regions[r.byStart[i]].original) > address
	})
	found := -1
	for i := candidates - 1; i >= 0 && address < r.maxEnd[i]; i-- {
		region := r.byStart[i]
		if !contains(region) {
			continue
		}
		if found >= 0 {
			panic("reference points into memory that the cloned value reaches in several ways")
		}
		found = region
	}
	return found
}

// copied returns the pointer into the copy of the given region that corresponds to the given pointer
// into its original.
func (r *regionIndex) copied(pointer reflect.Value, region int) reflect.Value {
	offset := uintptr(pointer.UnsafePointer()) - uintptr(r.regions[region].original)
	return reflect.NewAt(pointer.Type().Elem(), unsafe.Add(r.regions[region].copy, offset)).Convert(pointer.Type())
}
