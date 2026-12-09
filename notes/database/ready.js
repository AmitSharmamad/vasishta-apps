// The health check: well once the replica set of one takes writes. The first time, it makes the
// set. Its address is the one on the host machine, so that a driver that looks it up finds it.
try {
  rs.status();
} catch (error) {
  if (error.codeName !== "NotYetInitialized") throw error;
  rs.initiate({ _id: "notes", members: [{ _id: 0, host: "127.0.0.1:4309" }] });
}
if (!db.hello().isWritablePrimary) quit(1);
