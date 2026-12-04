package wormhole

import (
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestImageReferenceRequestSnapshotOwnsBytes(t *testing.T) {
	t.Parallel()
	input := []types.ImageMedia{{Data: []byte("image"), MimeType: "image/png"}}
	builder := &ImageRequestBuilder{request: &types.ImageRequest{}}
	builder.ReferenceImages(input...)
	input[0].Data[0] = 'x'
	if string(builder.request.ReferenceImages[0].Data) != "image" {
		t.Fatal("builder retained caller-owned image bytes")
	}
	snapshot := cloneImageRequest(builder.request)
	builder.request.ReferenceImages[0].Data[0] = 'y'
	builder.request.ReferenceImages[0].MimeType = "image/jpeg"
	if string(snapshot.ReferenceImages[0].Data) != "image" || snapshot.ReferenceImages[0].MimeType != "image/png" {
		t.Fatal("request snapshot retained builder-owned reference images")
	}
}
