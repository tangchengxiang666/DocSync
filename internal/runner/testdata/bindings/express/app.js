const express=require('express');
const app=express();
app.get('/q',(req,res)=>{
 const page=req.query.page;
 const filter=req.query['filter'];
 res.json({page,filter});
});
module.exports=app;
