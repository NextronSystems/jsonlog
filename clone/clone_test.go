package clone

import (
	"fmt"
	"testing"

	"github.com/NextronSystems/jsonlog"
	"github.com/NextronSystems/jsonlog/thorlog/v3"
	"github.com/stretchr/testify/assert"
)

// TestCloneOverlappingSlices checks that byte slices sharing memory with each other and with an
// object do not affect the references to other fields of that object.
func TestCloneOverlappingSlices(t *testing.T) {
	type object struct {
		Name      string
		Hash      [4]byte
		Reference *jsonlog.Reference
	}
	for _, objects := range []int{1, 100} {
		type event struct {
			Objects []*object
			Data    [][]byte
		}
		var original event
		for i := 0; i < objects; i++ {
			o := &object{Name: fmt.Sprint("object ", i)}
			o.Reference = &jsonlog.Reference{Base: o, PointedField: &o.Name}
			original.Objects = append(original.Objects, o)
			buffer := []byte("buffer")
			original.Data = append(original.Data, buffer[:4], buffer[2:], o.Hash[:])
		}
		copied := Clone(original)
		assert.Equal(t, original, copied)
		for i, o := range copied.Objects {
			assert.NotSame(t, original.Objects[i], o)
			assert.Same(t, o, o.Reference.Base)
			assert.Same(t, &o.Name, o.Reference.PointedField)
		}
	}
}

// TestCloneSharedSlice checks that a slice used twice is copied once,
// so that references to its elements stay unambiguous.
func TestCloneSharedSlice(t *testing.T) {
	type item struct{ Name string }
	type event struct {
		First, Second []item
		Reference     *jsonlog.Reference
	}
	items := []item{{"a"}, {"b"}}
	original := &event{First: items, Second: items}
	original.Reference = &jsonlog.Reference{Base: original, PointedField: &items[1].Name}
	copied := Clone(original)
	assert.NotSame(t, &items[0], &copied.First[0])
	assert.Same(t, &copied.First[0], &copied.Second[0])
	assert.Same(t, &copied.First[1].Name, copied.Reference.PointedField)
}

// TestCloneAmbiguousReference checks that a reference to a field that another pointer targets
// as well, which means that the field is copied twice, is rejected.
func TestCloneAmbiguousReference(t *testing.T) {
	type object struct {
		Name      string
		Reference *jsonlog.Reference
	}
	type event struct {
		Object *object
		Name   *string
	}
	o := &object{Name: "object"}
	o.Reference = &jsonlog.Reference{Base: o, PointedField: &o.Name}
	assert.Panics(t, func() { Clone(event{Object: o, Name: &o.Name}) })
}

// TestCloneReferenceByValue checks that references that are not behind a pointer are rejected.
func TestCloneReferenceByValue(t *testing.T) {
	type object struct {
		Name      string
		Reference jsonlog.Reference
	}
	original := &object{Name: "object"}
	original.Reference = jsonlog.Reference{Base: original, PointedField: &original.Name}
	assert.Panics(t, func() { Clone(original) })
	assert.Panics(t, func() { Clone(map[string]object{"object": *original}) })
	assert.Panics(t, func() { Clone[any](*original) })
	assert.Panics(t, func() { Clone([]jsonlog.Reference{original.Reference}) })
}

// TestCloneBaseByValue checks references whose base is not the target of a pointer
// in the copied value, but an element of a slice.
func TestCloneBaseByValue(t *testing.T) {
	type object struct {
		Name      string
		Reference *jsonlog.Reference
	}
	type event struct{ Objects []object }
	original := event{Objects: make([]object, 3)}
	for i := range original.Objects {
		o := &original.Objects[i]
		o.Reference = &jsonlog.Reference{Base: o, PointedField: &o.Name}
	}
	copied := Clone(original)
	for i := range copied.Objects {
		o := &copied.Objects[i]
		assert.Same(t, o, o.Reference.Base)
		assert.Same(t, &o.Name, o.Reference.PointedField)
	}
}

// TestCloneEvent checks that the references of a cloned event resolve like those of the original.
func TestCloneEvent(t *testing.T) {
	process := thorlog.NewProcess(12)
	process.User = "Testuser"
	original := thorlog.NewAssessment(process, "Found process")
	original.Reasons = []thorlog.Reason{{
		StringMatches: thorlog.MatchStrings{{Field: jsonlog.NewReference(process, &process.User)}},
	}}
	copied := Clone(original)
	assert.Equal(t, original, copied)
	copiedProcess := copied.Subject.(*thorlog.Process)
	assert.NotSame(t, process, copiedProcess)
	reference := copied.Reasons[0].StringMatches[0].Field
	assert.Same(t, copiedProcess, reference.Base)
	assert.Same(t, &copiedProcess.User, reference.PointedField)
}

// BenchmarkClone measures the copying of assessments with many string matches.
func BenchmarkClone(b *testing.B) {
	for _, matches := range []int{100, 1000, 10000} {
		matches := matches
		// Each match references a field of the subject itself
		b.Run(fmt.Sprintf("subject field/%d", matches), func(b *testing.B) {
			process := thorlog.NewProcess(12)
			process.User = "Testuser"
			event := thorlog.NewAssessment(process, "Found process")
			for i := 0; i < matches; i++ {
				event.Reasons = append(event.Reasons, thorlog.Reason{
					StringMatches: thorlog.MatchStrings{{Field: jsonlog.NewReference(process, &process.User)}},
				})
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				Clone[thorlog.Event](event)
			}
		})
		// Each match references a field of a different object that is reachable from the subject
		b.Run(fmt.Sprintf("nested object field/%d", matches), func(b *testing.B) {
			process := thorlog.NewProcess(12)
			event := thorlog.NewAssessment(process, "Found process")
			process.Sections = make(thorlog.Sections, matches)
			for i := range process.Sections {
				data := &thorlog.SparseData{Length: 1}
				process.Sections[i].SparseData = data
				event.Reasons = append(event.Reasons, thorlog.Reason{
					StringMatches: thorlog.MatchStrings{{Field: jsonlog.NewReference(process, &data.Length)}},
				})
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				Clone[thorlog.Event](event)
			}
		})
	}
}

var globalName = "global"

// TestCloneNonHeapPointers checks pointers to memory outside of the heap, which is still pinned
// while the references are rebased.
func TestCloneNonHeapPointers(t *testing.T) {
	type event struct {
		Global    *string
		Empty     *struct{}
		Name      string
		Reference *jsonlog.Reference
	}
	original := &event{Global: &globalName, Empty: &struct{}{}}
	original.Reference = &jsonlog.Reference{Base: original, PointedField: &original.Name}
	copied := Clone(original)
	assert.Equal(t, "global", *copied.Global)
	assert.NotSame(t, &globalName, copied.Global)
	assert.Same(t, copied, copied.Reference.Base)
	assert.Same(t, &copied.Name, copied.Reference.PointedField)
}
