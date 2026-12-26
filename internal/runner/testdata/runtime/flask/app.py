from flask import Flask, request
from http import HTTPStatus
app = Flask(__name__)

"""
@app.get("/obsolete")
def old(): pass
"""

@app.post("/json")
def new():
    """Create a resource."""
    data = request.get_json(silent=True) or {}
    return {"name": data.get("name")}, HTTPStatus.CREATED

@app.patch("/edit")
def edit():
    return {"name": request.get_json(force=True)["name"]}, HTTPStatus.ACCEPTED

@app.route("/ping", methods=["HEAD", "OPTIONS"])
def ping():
    return "", HTTPStatus.NO_CONTENT
