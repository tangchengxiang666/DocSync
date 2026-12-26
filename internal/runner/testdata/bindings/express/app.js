const express=require('express');
const app=express();
app.get('/q',(req,res)=>{
 const page=req.query.page;
 const filter=req.query['filter'];
 res.json({page,filter});
});
app.get('/hdr', (req, res) => res.json([req.headers['x-token']]));
app.get('/get', (req, res) => res.json([req.header('X-Other')]));
app.get('/users/:id', (req, res) => res.json([req.get('X-Token')]));
module.exports=app;
