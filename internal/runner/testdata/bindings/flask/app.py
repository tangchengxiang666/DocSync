from flask import Flask,request
app=Flask(__name__)
@app.get("/idx")
def idx():
    return request.args.getlist("ids")
@app.get("/search")
def search():
    return [request.args.get("q"),request.args["sort"],request.args.getlist("tags")]
@app.delete("/remove")
def remove():
    return "",204
