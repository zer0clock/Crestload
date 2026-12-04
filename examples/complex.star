# examples/complex.star
#
# 覆盖 internal/script 的完整能力面：
#   * http.get/post/put/patch/delete/request + expect_status/timeout_ms
#   * Response.status/.ok/.error/.elapsed_ms/.text()/.header()/.json(path)
#   * 显式事务（continue_on_error=True/False）/ 自动事务
#   * ctx.vu_id/.iteration/.get/.set/.unset/.vars
#   * util.sleep/rand_int/choice/uuid/now_ms/env
#   * 条件分支、加权任务、每任务 think time、VU 生命周期钩子
#
# 目标接口为演示用途的假想 REST 服务；此文件同时用作语法/API 回归样例。
# 运行：
#   crestload run --script examples/complex.star \
#       --base-url http://127.0.0.1:8080 --users 20 --duration 60s

API = util.env("CRESTLOAD_API_PREFIX", "/api/v1")
REGIONS = ["cn", "us", "eu"]
CONTENT_TYPES = ["application/json", "application/json; charset=utf-8"]

def auth_headers(ctx):
    headers = {"X-Request-Id": util.uuid()}
    token = ctx.get("token", "")
    if token != "":
        headers["Authorization"] = "Bearer " + token
    return headers

def bootstrap(ctx):
    region = util.choice(REGIONS)
    ctx.set("region", region)
    r = http.post(
        API + "/session",
        name="POST /session",
        headers={"Content-Type": util.choice(CONTENT_TYPES), "X-Region": region},
        body='{"region": "' + region + '"}',
        timeout_ms=5000,
        expect_status=[200, 201],
    )
    if not r.ok:
        fail("bootstrap failed: status=" + str(r.status) + " error=" + r.error)
    ctx.set("token", r.json("token"))
    ctx.set("request_id", r.header("X-Request-Id"))
    ctx.set("boot_ms", str(util.now_ms()))

def read_resource(ctx):
    headers = auth_headers(ctx)
    rid = str(util.rand_int(1, 1000))
    r = http.request(ctx, "GET", API + "/resources/" + rid, name="GET /resources/{id}", headers=headers)
    ctx.set("last_status", str(r.status))
    ctx.set("last_etag", r.header("ETag"))
    if r.ok:
        ctx.set("last_title", str(r.json("title")))
    elif r.status >= 500:
        # 5xx 不抛错：r.ok 为 False，可自行决定是否重试/记录。
        ctx.set("last_error", r.error)

def mutate_resource(ctx):
    headers = auth_headers(ctx)
    headers["Content-Type"] = "application/json"
    rid = str(util.rand_int(1, 100))

    def flow():
        r1 = http.put(
            API + "/resources/" + rid,
            name="PUT /resources/{id}",
            headers=headers,
            body='{"title": "demo"}',
            expect_status=[200, 204],
        )
        if not r1.ok:
            fail("update failed: status=" + str(r1.status))
        r2 = http.patch(
            API + "/resources/" + rid,
            name="PATCH /resources/{id}",
            headers=headers,
            body='{"tags": ["a", "b"]}',
            expect_status=[200],
        )
        if not r2.ok:
            fail("patch failed: status=" + str(r2.status))
        http.delete(
            API + "/resources/" + rid + "/lock",
            name="DELETE /resources/{id}/lock",
            headers=headers,
            expect_status=[200, 204, 404],
        )

    # continue_on_error=True：事务内脚本错误会被记录，但迭代继续执行。
    transaction(ctx, "mutate_flow", flow, continue_on_error=True)

def flaky_flow(ctx):
    headers = auth_headers(ctx)

    def flow():
        r = http.get(API + "/flaky", name="GET /flaky", headers=headers)
        if not r.ok:
            fail("flaky endpoint failed: status=" + str(r.status))

    transaction(ctx, "flaky_flow", flow, continue_on_error=True)
    ctx.set("flaky_done_ms", str(util.now_ms()))

def auto_flow(ctx):
    # 不显式调用 transaction：crestload 用任务名 "auto" 自动记录一次事务。
    headers = auth_headers(ctx)
    http.get(API + "/health", name="GET /health", headers=headers)
    http.get(API + "/version", name="GET /version", headers=headers, expect_status=[200, 404])

def vu_stop(ctx):
    token = ctx.get("token", "")
    if token == "":
        return
    http.request(
        ctx,
        "DELETE",
        API + "/session",
        name="DELETE /session",
        headers={"Authorization": "Bearer " + token},
        expect_status=[200, 204, 401],
    )

add_task("mutate", mutate_resource, weight=5, wait_min=0.5, wait_max=1.5)
add_task("read", read_resource, weight=4, wait_min=0.2, wait_max=0.8)
add_task("auto", auto_flow, weight=2, wait_min=0.1, wait_max=0.4)
add_task("flaky", flaky_flow, weight=1, wait_min=1, wait_max=2)

add_vu_start(bootstrap)
add_vu_stop(vu_stop)
