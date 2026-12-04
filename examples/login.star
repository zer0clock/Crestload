# examples/login.star
#
# 场景：登录 / Token 复用 / 加权任务 / 显式事务 / 条件分支。
#
# 运行示例（base URL 指向被测服务）：
#   crestload run --script examples/login.star \
#       --base-url http://127.0.0.1:8080 --users 50 --duration 120s
#
# 环境变量（注册阶段可用 util.env 读取，也可由 --variables 提供 VU 变量）：
#   CRESTLOAD_USER / CRESTLOAD_PASS
#
# 语法要点：
#   * 顶层 = 注册阶段：只做 add_task/add_vu_start/add_vu_stop 与常量声明；
#     这里调用 http.* / util.sleep / transaction 会直接报错，不会发请求。
#   * 任务函数可以声明一个 ctx 参数（推荐），也可以是无参函数。
#   * ctx 变量是字符串键值，随 VU 生命周期保存（底层是 host.Vars()）。

USER = util.env("CRESTLOAD_USER", "demo")
PASS = util.env("CRESTLOAD_PASS", "secret")
LOGIN_BODY = '{"username": "' + USER + '", "password": "' + PASS + '"}'

def login(ctx):
    r = http.post(
        "/v1/login",
        name="POST /v1/login",
        headers={"Content-Type": "application/json"},
        body=LOGIN_BODY,
        expect_status=[200],
    )
    if not r.ok:
        fail("login failed: status=" + str(r.status) + " error=" + r.error)
    token = r.json("data.token")
    if token == None:
        fail("login response missing data.token")
    ctx.set("token", token)
    return token

def ensure_token(ctx):
    token = ctx.get("token", "")
    if token == "":
        token = login(ctx)
    return token

def vu_start(ctx):
    # 每个 VU 启动时登录一次，后续任务复用 token。
    login(ctx)
    ctx.set("session", util.uuid())
    ctx.set("started_ms", str(util.now_ms()))

def vu_stop(ctx):
    token = ctx.get("token", "")
    if token == "":
        return
    http.post(
        "/v1/logout",
        name="POST /v1/logout",
        headers={"Authorization": "Bearer " + token},
        expect_status=[200, 204],
    )

def browse(ctx):
    token = ensure_token(ctx)
    headers = {"Authorization": "Bearer " + token}

    def flow():
        r = http.get("/v1/products?limit=20", name="GET /v1/products", headers=headers)
        if not r.ok:
            fail("products failed: status=" + str(r.status))
        items = r.json("data.items")
        if items == None or len(items) == 0:
            return
        pid = items[util.rand_int(0, len(items) - 1)]["id"]
        http.get("/v1/products/" + str(pid), name="GET /v1/products/{id}", headers=headers)
        if util.rand_int(1, 4) == 1:
            http.post(
                "/v1/cart",
                name="POST /v1/cart",
                headers=headers,
                body='{"product_id": ' + str(pid) + ', "qty": 1}',
                expect_status=[200, 201],
            )

    # 显式事务：事务内任何 target/generator 失败都会让事务 outcome 变为失败。
    transaction(ctx, "browse_flow", flow)

def checkout(ctx):
    token = ensure_token(ctx)
    headers = {"Authorization": "Bearer " + token, "Content-Type": "application/json"}

    if util.rand_int(1, 3) != 1:
        # 加权之外的细粒度条件：多数迭代只看结算页，不下单。
        http.get("/v1/checkout/preview", name="GET /v1/checkout/preview", headers=headers)
        return

    def flow():
        r = http.post(
            "/v1/orders",
            name="POST /v1/orders",
            headers=headers,
            body='{"sku": "demo-1", "qty": 1}',
            expect_status=[201],
        )
        if not r.ok:
            fail("order failed: status=" + str(r.status))
        oid = r.json("data.order_id")
        if oid == None:
            fail("order response missing data.order_id")
        ctx.set("order_id", str(oid))
        http.get("/v1/orders/" + str(oid), name="GET /v1/orders/{id}", headers=headers)

    transaction(ctx, "checkout_flow", flow, continue_on_error=False)

add_task("browse", browse, weight=6, wait_min=1, wait_max=3)
add_task("checkout", checkout, weight=3, wait_min=2, wait_max=4)
add_task("relogin", login, weight=1, wait_min=5, wait_max=10)

add_vu_start(vu_start)
add_vu_stop(vu_stop)
