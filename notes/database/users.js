// Runs once, on an empty volume. The app writes both databases. The agent's user reads the pages
// and their versions in "notes", by name, and nothing else.
const notes = db.getSiblingDB("notes");
db.getSiblingDB("private").createUser({
  user: "app",
  pwd: process.env.APP_PASSWORD,
  roles: [
    { role: "readWrite", db: "notes" },
    { role: "readWrite", db: "private" },
  ],
});
const reads = ["find", "collStats", "listIndexes"];
notes.createRole({
  role: "readPages",
  privileges: [
    { resource: { db: "notes", collection: "pages" }, actions: reads },
    { resource: { db: "notes", collection: "versions" }, actions: reads },
    // So that a client can ask what there is.
    { resource: { db: "notes", collection: "" }, actions: ["listCollections"] },
  ],
  roles: [],
});
notes.createUser({
  user: "reader",
  pwd: process.env.READER_PASSWORD,
  roles: ["readPages"],
});
// The volume is whole now: compose.yaml clears one that still has this file.
db.adminCommand({ fsync: 1 });
require("fs").rmSync("/data/db/making");
