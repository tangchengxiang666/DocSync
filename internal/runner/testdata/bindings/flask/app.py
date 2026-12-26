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

@app.post("/form")
def form():
    return [request.form.get("title"), request.form.getlist("tags")]

@app.post("/files")
def files():
    upload = request.files.get("file")
    return [upload.filename if upload else None, request.form.get("title")]

@app.get("/headers")
def headers():
    return [request.headers.get("X-Token")]

@app.get("/cookies")
def cookies():
    return [request.cookies.get("sid")]
