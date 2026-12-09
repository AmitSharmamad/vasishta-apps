"""The app stands up: a signed-in user creates, reads and lists an event."""

from conftest import App


def test_an_event_is_created_read_and_listed(app: App) -> None:
    new = {
        "title": "Review",
        "start": "2027-03-25T10:00:00",
        "end": "2027-03-25T11:00:00",
        "time_zone": "Europe/Berlin",
        "people": ["ben@test.example"],
        "room": "small",
    }
    made = app.api.post("/events", json=new)
    assert made.status_code == 201, made.text
    assert made.json()["start_utc"] == "2027-03-25T09:00:00Z"
    assert app.api.get(f"/events/{made.json()['id']}").json() == made.json()
    when = {"from": "2027-03-25T00:00:00+01:00", "to": "2027-03-26T00:00:00+01:00"}
    assert app.api.get("/events", params=when).json()["events"] == [made.json()]
    assert [one["change"] for one in app.changes()] == ["added"]
    spec = app.bare.get("/openapi.json").json()
    assert spec["openapi"].startswith("3.1")
    assert len([m for path in spec["paths"].values() for m in path]) == 11


def test_the_date_of_an_answer_is_the_apps_own_time(app: App) -> None:
    app.controls.put("/time", json={"now": "2027-03-23T09:00:00+01:00"}).raise_for_status()
    for client in (app.api, app.bare):
        assert client.get("/people").headers.get_list("date") == ["Tue, 23 Mar 2027 08:00:00 GMT"]
