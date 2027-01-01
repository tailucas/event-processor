from app.backend import use_go_backend


def test_use_go_backend_defaults_false(monkeypatch):
    monkeypatch.delenv("USE_GO_APP", raising=False)
    assert use_go_backend() is False


def test_use_go_backend_accepts_quoted_true(monkeypatch):
    monkeypatch.setenv("USE_GO_APP", '"TRUE"')
    assert use_go_backend() is True


def test_use_go_backend_explicit_values():
    assert use_go_backend("true") is True
    assert use_go_backend("'true'") is True
    assert use_go_backend("1") is True
    assert use_go_backend("yes") is True
    assert use_go_backend("false") is False
    assert use_go_backend("") is False
