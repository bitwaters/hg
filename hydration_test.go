package main

import (
	"context"
	"errors"
	"github.com/beilunyang/openhongguo/sdk/model"
	"testing"
)

type batchFixture struct {
	details []model.SeriesDetail
	err     error
}

func (b batchFixture) GetSeriesBatch(context.Context, []string) ([]model.SeriesDetail, error) {
	return b.details, b.err
}
func TestClassificationFailureIsNotAnEmptySuccessfulPage(t *testing.T) {
	a := newAdapter()
	items := []drama{{ID: "7710503618658454553", Title: "Test"}}
	for _, reader := range []batchFixture{{err: errors.New("upstream timeout")}, {details: []model.SeriesDetail{}}} {
		got, err := a.hydrateDramas(context.Background(), reader, items)
		if err == nil || got != nil {
			t.Fatal("failed metadata became a successful empty classification", got, err)
		}
	}
	got, err := a.hydrateDramas(context.Background(), batchFixture{details: []model.SeriesDetail{{Series: &model.Series{SeriesSummary: model.SeriesSummary{ID: items[0].ID, Title: "Test"}, ContentType: model.ContentMotionComic}}}}, items)
	if err != nil || len(got) != 1 || got[0].ContentType != "comic" {
		t.Fatal(got, err)
	}
}
