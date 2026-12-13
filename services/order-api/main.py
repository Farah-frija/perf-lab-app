"""order-api (Service A) — entry point: POST /order.

Validates the order, asks pricing-engine (Service B) for the price, returns the consolidated result.
No observability library on purpose: Beyla (eBPF) measures the server side (k6 -> A)
and the client side (A -> B) from the kernel.
"""
import os
from contextlib import asynccontextmanager

import httpx
from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

PRICING_URL = os.getenv("PRICING_URL", "http://pricing-engine:8080")
PRICING_TIMEOUT_S = float(os.getenv("PRICING_TIMEOUT_S", "5"))


class Order(BaseModel):
    item: str = Field(min_length=1, max_length=64)
    qty: int = Field(gt=0, le=1000)


@asynccontextmanager
async def lifespan(app: FastAPI):
    # One shared client = reused keep-alive connections to B (no TCP handshake per request).
    # Large pool: if the pool were full, requests would WAIT inside A before reaching the socket.
    # Beyla would count that wait as A's "internal" time and break T_internal(A) = T_server(A) - T_client(A->B).
    app.state.client = httpx.AsyncClient(
        base_url=PRICING_URL,
        timeout=PRICING_TIMEOUT_S,
        limits=httpx.Limits(max_connections=500, max_keepalive_connections=100),
    )
    yield
    await app.state.client.aclose()


app = FastAPI(title="order-api", lifespan=lifespan)


@app.post("/order")
async def create_order(order: Order):
    try:
        r = await app.state.client.get("/price", params={"item": order.item, "qty": order.qty})
    except httpx.HTTPError as e:
        raise HTTPException(status_code=502, detail=f"pricing-engine unreachable: {type(e).__name__}")

    # B failed -> A fails too (error propagation), but with 502 "Bad Gateway":
    # the status code itself says "the problem is downstream".
    if r.status_code != 200:
        raise HTTPException(status_code=502, detail=f"pricing-engine returned {r.status_code}")

    price = r.json()
    return {
        "status": "accepted",
        "item": order.item,
        "qty": order.qty,
        "unit_price": price["unit_price"],
        "total": round(price["total"], 2),
    }
