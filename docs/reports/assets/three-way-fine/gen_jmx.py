#!/usr/bin/env python3
"""Generate the JMeter test plan equivalent to loadtest/crestload.yaml.

Four thread groups mirror crestload transaction weights 3:1:3:1
(http-read 3, http-write 1, ws-echo 3, ws-fixed 1).  WebSocket groups use the
JMeter WebSocket Samplers plugin (net.luminis.jmeter) with one persistent
connection per thread ("Open Connection" once, then request-response).
"""
import os

OUT = os.environ.get("JMX_OUT", "/opt/bench/scenarios/loadtest.jmx")


def prop(name, default):
    return "${__P(%s,%s)}" % (name, default)


def httpsampler(name, path, method="GET", body=None, content_type=None, assert_contains=None):
    args = ""
    if body is not None:
        args = (
            '<elementProp name="" elementType="HTTPArgument">'
            '<boolProp name="HTTPArgument.always_encode">false</boolProp>'
            '<stringProp name="Argument.value">%s</stringProp>'
            '<stringProp name="Argument.metadata">=</stringProp>'
            '</elementProp>' % body
        )
    hdr = ""
    if content_type:
        hdr = (
            '<HeaderManager guiclass="HeaderPanel" testclass="HeaderManager" testname="headers">'
            '<collectionProp name="HeaderManager.headers">'
            '<elementProp name="" elementType="Header">'
            '<stringProp name="Header.name">Content-Type</stringProp>'
            '<stringProp name="Header.value">%s</stringProp>'
            '</elementProp></collectionProp></HeaderManager><hashTree/>' % content_type
        )
    asrt = ""
    if assert_contains:
        asrt = (
            '<ResponseAssertion guiclass="AssertionGui" testclass="ResponseAssertion" testname="assert body">'
            '<collectionProp name="Asserion.test_strings">'
            '<stringProp name="49586">%s</stringProp>'
            '</collectionProp>'
            '<stringProp name="Assertion.custom_message"></stringProp>'
            '<stringProp name="Assertion.test_field">Assertion.response_data</stringProp>'
            '<boolProp name="Assertion.assume_success">false</boolProp>'
            '<intProp name="Assertion.test_type">16</intProp>'
            '</ResponseAssertion><hashTree/>' % assert_contains
        )
    return (
        '<HTTPSamplerProxy guiclass="HttpTestSampleGui" testclass="HTTPSamplerProxy" testname="%s">'
        '<elementProp name="HTTPsampler.Arguments" elementType="Arguments">'
        '<collectionProp name="Arguments.arguments">%s</collectionProp></elementProp>'
        '<stringProp name="HTTPSampler.domain">%s</stringProp>'
        '<stringProp name="HTTPSampler.port">%s</stringProp>'
        '<stringProp name="HTTPSampler.protocol">http</stringProp>'
        '<stringProp name="HTTPSampler.contentEncoding"></stringProp>'
        '<stringProp name="HTTPSampler.path">%s</stringProp>'
        '<stringProp name="HTTPSampler.method">%s</stringProp>'
        '<boolProp name="HTTPSampler.follow_redirects">false</boolProp>'
        '<boolProp name="HTTPSampler.auto_redirects">false</boolProp>'
        '<boolProp name="HTTPSampler.use_keepalive">true</boolProp>'
        '<boolProp name="HTTPSampler.DO_MULTIPART_POST">false</boolProp>'
        '<stringProp name="HTTPSampler.implementation">HttpClient4</stringProp>'
        '</HTTPSamplerProxy>'
        '<hashTree>%s%s</hashTree>' % (name, args, prop("host", "127.0.0.1"), prop("port", "8080"),
                                       path, method, hdr, asrt)
    )


def ws_open(name, path):
    return (
        '<eu.luminis.jmeter.wssampler.OpenWebSocketSampler guiclass="eu.luminis.jmeter.wssampler.OpenWebSocketSamplerGui" '
        'testclass="eu.luminis.jmeter.wssampler.OpenWebSocketSampler" testname="%s">'
        '<stringProp name="server">%s</stringProp>'
        '<stringProp name="port">%s</stringProp>'
        '<stringProp name="path">%s</stringProp>'
        '<stringProp name="connectionTimeout">5000</stringProp>'
        '<stringProp name="readTimeout">5000</stringProp>'
        '</eu.luminis.jmeter.wssampler.OpenWebSocketSampler><hashTree/>' % (
            name, prop("host", "127.0.0.1"), prop("port", "8080"), path)
    )


def ws_rr(name, payload, expect, read_timeout=5000):
    return (
        '<eu.luminis.jmeter.wssampler.RequestResponseWebSocketSampler '
        'guiclass="eu.luminis.jmeter.wssampler.RequestResponseWebSocketSamplerGui" '
        'testclass="eu.luminis.jmeter.wssampler.RequestResponseWebSocketSampler" testname="%s">'
        '<stringProp name="requestData">%s</stringProp>'
        '<boolProp name="createNewConnection">false</boolProp>'
        '<boolProp name="loadDataFromFile">false</boolProp>'
        '<stringProp name="dataFile"></stringProp>'
        '<stringProp name="readTimeout">%d</stringProp>'
        '</eu.luminis.jmeter.wssampler.RequestResponseWebSocketSampler>'
        '<hashTree>'
        '<ResponseAssertion guiclass="AssertionGui" testclass="ResponseAssertion" testname="assert body">'
        '<collectionProp name="Asserion.test_strings"><stringProp name="49586">%s</stringProp></collectionProp>'
        '<stringProp name="Assertion.custom_message"></stringProp>'
        '<stringProp name="Assertion.test_field">Assertion.response_data</stringProp>'
        '<boolProp name="Assertion.assume_success">false</boolProp>'
        '<intProp name="Assertion.test_type">16</intProp>'
        '</ResponseAssertion><hashTree/>'
        '</hashTree>' % (name, payload, read_timeout, expect)
    )


def timer(name, offset, rand):
    return (
        '<UniformRandomTimer guiclass="UniformRandomTimerGui" testclass="UniformRandomTimer" testname="%s">'
        '<stringProp name="ConstantTimer.delay">%d</stringProp>'
        '<stringProp name="RandomTimer.range">%d</stringProp>'
        '</UniformRandomTimer><hashTree/>' % (name, offset, rand)
    )


def thread_group(name, threads):
    return (
        '<ThreadGroup guiclass="ThreadGroupGui" testclass="ThreadGroup" testname="%s">'
        '<stringProp name="ThreadGroup.on_sample_error">continue</stringProp>'
        '<elementProp name="ThreadGroup.main_controller" elementType="LoopController">'
        '<boolProp name="LoopController.continue_forever">true</boolProp>'
        '<stringProp name="LoopController.loops">-1</stringProp></elementProp>'
        '<stringProp name="ThreadGroup.num_threads">%s</stringProp>'
        '<stringProp name="ThreadGroup.ramp_time">%s</stringProp>'
        '<boolProp name="ThreadGroup.scheduler">true</boolProp>'
        '<stringProp name="ThreadGroup.duration">%s</stringProp>'
        '<stringProp name="ThreadGroup.delay">0</stringProp>'
        '<boolProp name="ThreadGroup.same_user_on_next_iteration">true</boolProp>'
        '</ThreadGroup>' % (name, threads, prop("rampup", "5"), prop("duration", "45"))
    )


def main():
    parts = []
    parts.append('<jmeterTestPlan version="1.2" properties="5.0" jmeter="5.6.3">')
    parts.append('<hashTree>')
    parts.append(
        '<TestPlan guiclass="TestPlanGui" testclass="TestPlan" testname="loadtarget-http-ws">'
        '<boolProp name="TestPlan.functional_mode">false</boolProp>'
        '<boolProp name="TestPlan.tearDown_on_shutdown">true</boolProp>'
        '<boolProp name="TestPlan.serialize_threadgroups">false</boolProp>'
        '</TestPlan>'
    )
    parts.append('<hashTree>')

    parts.append(thread_group("http-read", prop("tg_read", "38")))
    parts.append('<hashTree>')
    parts.append(httpsampler("GET /ping", "/ping", assert_contains="pong"))
    parts.append(httpsampler("GET /json", "/json", assert_contains="load-target"))
    parts.append(timer("think 10-30ms", 10, 20))
    parts.append('</hashTree>')

    parts.append(thread_group("http-write", prop("tg_write", "12")))
    parts.append('<hashTree>')
    parts.append(httpsampler("POST /api/echo", "/api/echo", method="POST",
                             body='{"hello":"world"}', content_type="application/json",
                             assert_contains="ok"))
    parts.append(timer("think 10-30ms", 10, 20))
    parts.append('</hashTree>')

    parts.append(thread_group("ws-echo", prop("tg_wsecho", "38")))
    parts.append('<hashTree>')
    parts.append(
        '<OnceOnlyController guiclass="OnceOnlyControllerGui" testclass="OnceOnlyController" testname="open once">'
        '</OnceOnlyController><hashTree>'
        + ws_open("open ws-echo", "/ws") +
        '</hashTree>'
    )
    parts.append(ws_rr("ws-echo", "hello-loadtarget", "hello-loadtarget"))
    parts.append(timer("think 5-20ms", 5, 15))
    parts.append('</hashTree>')

    parts.append(thread_group("ws-fixed", prop("tg_wsfixed", "12")))
    parts.append('<hashTree>')
    parts.append(
        '<OnceOnlyController guiclass="OnceOnlyControllerGui" testclass="OnceOnlyController" testname="open once">'
        '</OnceOnlyController><hashTree>'
        + ws_open("open ws-fixed", "/ws?mode=fixed") +
        '</hashTree>'
    )
    parts.append(ws_rr("ws-fixed", "ignored", "ok"))
    parts.append(timer("think 5-20ms", 5, 15))
    parts.append('</hashTree>')

    parts.append('</hashTree>')
    parts.append('</hashTree>')
    parts.append('</jmeterTestPlan>')
    text = "\n".join(parts).replace("$", chr(36))
    with open(OUT, "w") as f:
        f.write(text)
    print("wrote", OUT, os.path.getsize(OUT), "bytes")


if __name__ == "__main__":
    main()
