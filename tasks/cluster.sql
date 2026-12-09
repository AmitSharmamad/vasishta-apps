-- Run once, when the database volume is new: keeps the reader role out of all but the app's database.
REVOKE ALL ON DATABASE postgres, template1 FROM PUBLIC;
