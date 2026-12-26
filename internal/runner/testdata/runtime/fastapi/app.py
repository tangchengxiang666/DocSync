from fastapi import FastAPI, status
app = FastAPI()

"""
@app.get("/example")
def example(): pass
"""

# @app.get("/removed")
@app.get("/old/{id}")
@app.get("/new/{id}")
def read(id: int, q: str = "") -> str:
    return q

@app.api_route("/events", methods=["POST", "PUT"], status_code=status.HTTP_202_ACCEPTED)
def event(tag: str) -> str:
    return tag

@app.api_route("/ping")
def ping():
    return {"ok": True}

@app.head("/meta")
def head():
    return None

@app.options("/meta")
def options():
    return {}

@app.trace("/trace")
def trace():
    return {}

@app.get(tags=["items"], path="/items")
def items() -> list[int]:
    return [1]
