from fastapi import FastAPI,Depends,Query,Header,Cookie,Security
from fastapi.security import APIKeyCookie,APIKeyQuery,HTTPBearer,OAuth2PasswordBearer
app=FastAPI()
class CallDep:
    def __call__(self, kq: str = Query(...), x_call: str = Header(...), sid: str = Cookie(None)):
        return kq
cd = CallDep()
@app.get("/callable")
def call(c=Depends(cd)):return {}
keyQ=APIKeyQuery(name="key")
keyC=APIKeyCookie(name="cookie")
bearer=HTTPBearer()
oauth=OAuth2PasswordBearer(tokenUrl="token")
@app.get("/q")
def secq(k=Security(keyQ)):return {}
@app.get("/c")
def secc(k=Security(keyC)):return {}
@app.get("/b")
def secb(k=Security(bearer)):return {}
@app.get("/o")
def seco(k=Security(oauth)):return {}
