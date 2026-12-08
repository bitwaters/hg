package main

import (
	"context"
	"github.com/beilunyang/openhongguo/sdk/model"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicClassificationCacheReturnsNoPlaybackOrDeviceData(t *testing.T) {
	a := newAdapter()
	id := "8810503618658454553"
	_, e := a.hydrateDramas(context.Background(), batchFixture{details: []model.SeriesDetail{{Series: &model.Series{SeriesSummary: model.SeriesSummary{ID: id, Title: "comic"}, ContentType: model.ContentMotionComic}}}}, []drama{{ID: id}})
	if e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	a.serveCatalogMetadata(w, httptest.NewRequest("POST", "/api/catalog-metadata", strings.NewReader(`{"ids":["`+id+`"]}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"contentType":"comic"`) || strings.Contains(w.Body.String(), "episodes") || a.sdkPool != nil {
		t.Fatal(w.Code, w.Body.String())
	}
}
