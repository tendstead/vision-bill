import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from PIL import Image

from bench import Client, benchmark
from worker import correct


class BenchmarkTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.photo = self.root / "sample.jpg"
        Image.new("RGB", (40, 20), "red").save(self.photo, exif=Image.Exif())
        self.out = self.root / "results"

    def test_missing_model_preserves_baseline_and_original(self):
        original = self.photo.read_bytes()
        rows = benchmark(Client(self.root, True, False, 5), [self.photo], self.out)
        self.assertEqual([row["mode"] for row in rows], ["baseline", "orientation"])
        self.assertEqual(rows[0]["status"], "ok")
        self.assertTrue(rows[1]["status"].startswith("unavailable"))
        self.assertEqual((self.out / rows[1]["file"]).read_bytes(), original)
        self.assertEqual(self.photo.read_bytes(), original)

    def test_malformed_then_exif(self):
        broken = self.root / "broken.png"
        broken.write_bytes(b"broken")
        tags = Image.Exif()
        tags[274] = 6
        Image.new("RGB", (40, 20)).save(self.photo, exif=tags)
        rows = benchmark(Client(self.root, False, False, 5), [broken, self.photo], self.out)
        self.assertTrue(rows[0]["fallback"])
        with Image.open(self.out / rows[1]["file"]) as result:
            self.assertEqual(result.size, (20, 40))
            self.assertNotIn(274, result.getexif())

    def test_timeout_and_restart(self):
        client = Client(self.root, False, False, 0)
        self.addCleanup(client.stop)
        data = self.photo.read_bytes()
        with patch("bench.Client.receive", side_effect=[("ready", 0), TimeoutError]):
            self.assertEqual(client.run(data, False, False)[0], "TimeoutError")
        self.assertIsNone(client.process)
        client.timeout = 5
        self.assertEqual(client.run(data, False, False)[0], "ok")

    def test_dimension_limit(self):
        with patch("worker.MAX_PIXELS", 100), self.assertRaises(ValueError):
            correct(self.photo.read_bytes(), None, None)
