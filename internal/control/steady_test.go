package control

import (
	"testing"

	"crestload/internal/model"
)

func TestComputeSteady(t *testing.T) {
	if got := computeSteady(nil, 0); got != nil {
		t.Fatalf("no warmup = %+v", got)
	}
	points := []model.SeriesPoint{
		{T: 0, QPS: 100, TPS: 10, P95RequestMS: 5, TargetErrors: 1, GeneratorErrors: 2},
		{T: 1, QPS: 200, TPS: 20, P95RequestMS: 10},
		{T: 2, QPS: 300, TPS: 30, P95RequestMS: 15, TargetErrors: 3},
	}
	if got := computeSteady(points, 5); got != nil {
		t.Fatalf("window without points = %+v", got)
	}
	steady := computeSteady(points, 1)
	if steady == nil {
		t.Fatal("nil steady summary")
	}
	if steady.FromSeconds != 1 || steady.Points != 2 {
		t.Fatalf("summary window = %+v", steady)
	}
	if steady.QPS != 250 || steady.TPS != 25 || steady.P95RequestMS != 12.5 {
		t.Fatalf("summary values = %+v", steady)
	}
	if steady.TargetErrors != 3 || steady.GeneratorErrors != 0 {
		t.Fatalf("summary errors = %+v", steady)
	}
}
