"""Repairing a store: @patch stacks with keyword arguments, tmp_path, and messages in Lithuanian."""

from unittest.mock import MagicMock, patch


def repair(path, backend):
    """Rebuild the index; returns a message for the user."""
    if not path.exists():
        return f"Introuvable : {path.name}"
    backend.rebuild(path)
    return "Réparé ✓"


@patch("shutil.copy")
def test_missing_store(mock_copy, tmp_path):
    assert repair(tmp_path / "absent-é.db", MagicMock()) == "Introuvable : absent-é.db"


@patch("shutil.copy")
@patch("shutil.move")
def test_rebuild_called(mock_move, mock_copy, tmp_path):
    p = tmp_path / "s.db"
    p.write_text("")
    backend = MagicMock()
    assert repair(p, backend) == "Réparé ✓"
    backend.rebuild.assert_called_once_with(p)


@patch("os.replace", create=True)
@patch("shutil.rmtree")
@patch("shutil.copy")
def test_three_patches(mock_copy, mock_rmtree, mock_replace, tmp_path):
    p = tmp_path / "s.db"
    p.write_text("")
    assert repair(p, MagicMock()).startswith("Réparé")


@patch.object(MagicMock, "rebuild", create=True)
def test_patch_object(mock_rebuild, tmp_path):
    p = tmp_path / "s.db"
    p.write_text("")
    repair(p, MagicMock())


def test_message_has_check_mark(tmp_path):
    p = tmp_path / "åäö.db"
    p.write_text("")
    assert "✓" in repair(p, MagicMock())


@patch("builtins.print")
def test_nothing_printed(mock_print, tmp_path):
    repair(tmp_path / "x.db", MagicMock())
    mock_print.assert_not_called()
