from typing import Optional
from fastapi import APIRouter, FastAPI
from pydantic import BaseModel

app = FastAPI()
router = APIRouter(prefix="/api/v1")


class CreateOrderReq(BaseModel):
    order_no: str
    amount: str  # Breaking: doc says number
    remark: Optional[str] = None


class OrderVO(BaseModel):
    id: int
    order_no: str
    channel: str  # Warning: missing in doc


@router.get("/orders/{order_id}", response_model=OrderVO)
async def get_order(order_id: int) -> OrderVO:
    ...


@router.post("/orders", response_model=OrderVO)
async def create_order(payload: CreateOrderReq) -> OrderVO:
    ...


@router.post("/orders/export")
async def export_orders(limit: int = 20):
    ...


app.include_router(router)
