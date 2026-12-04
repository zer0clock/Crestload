// Package report renders persisted run reports into CI-friendly artifacts.
// Everything here is pure formatting over model.Report: no run state, no I/O.
package report

import (
	"encoding/xml"
	"fmt"

	"crestload/internal/model"
)

const junitSuiteName = "crestload"

type junitProperty struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Body    string `xml:",chardata"`
}

type junitTestCase struct {
	Name      string        `xml:"name,attr"`
	Classname string        `xml:"classname,attr"`
	Time      string        `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
}

type junitTestSuite struct {
	XMLName    xml.Name        `xml:"testsuite"`
	Name       string          `xml:"name,attr"`
	Tests      int             `xml:"tests,attr"`
	Failures   int             `xml:"failures,attr"`
	Errors     int             `xml:"errors,attr"`
	Time       string          `xml:"time,attr"`
	Properties []junitProperty `xml:"properties>property,omitempty"`
	TestCases  []junitTestCase `xml:"testcase"`
}

// JUnit renders a run report as a JUnit XML document. The suite always carries a
// synthetic "run.completed" case plus one case per evaluated threshold so CI
// systems can display the gate outcome without custom parsing.
func JUnit(r model.Report) []byte {
	suite := junitTestSuite{
		Name: junitSuiteName,
		Time: fmt.Sprintf("%.3f", r.ElapsedSeconds),
		Properties: []junitProperty{
			{Name: "run_id", Value: r.RunID},
			{Name: "status", Value: string(r.Status)},
			{Name: "qps", Value: fmt.Sprintf("%.2f", r.QPS.Avg)},
			{Name: "tps", Value: fmt.Sprintf("%.2f", r.TPS.Avg)},
			{Name: "p95_request_ms", Value: fmt.Sprintf("%.2f", r.Latency.Request.P95MS)},
		},
	}
	if r.Status == model.RunStatusCompleted {
		suite.TestCases = append(suite.TestCases, junitTestCase{Name: "run.completed", Classname: junitSuiteName})
	} else {
		suite.TestCases = append(suite.TestCases, junitTestCase{
			Name: "run.completed", Classname: junitSuiteName,
			Failure: &junitFailure{Message: "run status: " + string(r.Status), Body: runFailureBody(r)},
		})
		suite.Failures++
	}
	for _, result := range r.Thresholds {
		testCase := junitTestCase{Name: result.Metric(), Classname: junitSuiteName + ".threshold"}
		if !result.Passed {
			testCase.Failure = &junitFailure{
				Message: result.Reason,
				Body:    fmt.Sprintf("actual=%v op=%s value=%v", result.Actual, result.Op, result.Value),
			}
			suite.Failures++
		}
		suite.TestCases = append(suite.TestCases, testCase)
	}
	suite.Tests = len(suite.TestCases)
	body, _ := xml.MarshalIndent(suite, "", "  ")
	return append([]byte(xml.Header), append(body, '\n')...)
}

func runFailureBody(r model.Report) string {
	body := ""
	for _, note := range r.Quality.Notes {
		body += note + "\n"
	}
	return body
}
