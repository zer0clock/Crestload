package api

import (
	"net/http"
	"testing"

	"crestload/internal/model"
)

func TestHandleListRunsFilter(t *testing.T) {
	mgr := &fakeManager{listItems: []model.RunSummary{}, listTotal: 0}
	rec := serve(runsServer(t, mgr), http.MethodGet, "/api/v1/runs?status=%20completed%20&q=%20Alpha%20", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered list = %d %s", rec.Code, rec.Body.String())
	}
	if mgr.listFilter.Status != "completed" || mgr.listFilter.Query != "Alpha" {
		t.Fatalf("list filter = %+v", mgr.listFilter)
	}

	mgr = &fakeManager{}
	if rec := serve(runsServer(t, mgr), http.MethodGet, "/api/v1/runs", nil); rec.Code != http.StatusOK {
		t.Fatalf("unfiltered list = %d", rec.Code)
	}
	if mgr.listFilter != (model.RunListFilter{}) {
		t.Fatalf("default filter = %+v", mgr.listFilter)
	}
}
