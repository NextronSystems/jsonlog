package thorlog

import (
	"fmt"

	"github.com/NextronSystems/jsonlog"
)

type DeepDiveChunk struct {
	jsonlog.ObjectHeader

	ChunkOffset HexNumber   `json:"chunk_offset" textlog:"chunk_offset"`
	ChunkEnd    HexNumber   `json:"chunk_end" textlog:"chunk_end"`
	Content     *SparseData `json:"content" textlog:"content,expand" jsonschema:"nullable"`

	// BeaconConfig contains information about a Cobalt Strike Beacon if the file contains one.
	BeaconConfig *BeaconConfig `json:"beacon_config,omitempty" textlog:"beacon,expand,omitempty"`
}

func (DeepDiveChunk) observed() {}

type HexNumber uint64

func (h HexNumber) String() string {
	return fmt.Sprintf("%#x", uint64(h))
}

const typeDeepDiveChunk = "file chunk"

func init() { AddLogObjectType(typeDeepDiveChunk, &DeepDiveChunk{}) }

func NewDeepDiveChunk() *DeepDiveChunk {
	return &DeepDiveChunk{
		ObjectHeader: jsonlog.ObjectHeader{
			Type: typeDeepDiveChunk,
		},
	}
}
