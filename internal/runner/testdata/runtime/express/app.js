const express = require("express");
const app = express();
app.use(express.json());
// app.get('/removed', (req, res) => res.json({}));
/* app.post("/draft", (req, res) => res.json({})); */
const help = "app.get('/demo', handler)";
app.post("/create", (req, res) => {
  // req.body.forbidden
  const title = req.body["title"];
  res.status(201).json({title});
});
app.delete("/empty", (req, res) => res.sendStatus(204));
app.route("/events").put((req,res) => res.status(202).end());
app.get("/ok", (req, res) => res.json({ok:true}));
module.exports = app;
