"""One local CPU worker. Only the explicit setup command uses the network."""
import hashlib
import io
import resource
import sys
import urllib.request
from pathlib import Path

from deskew import correction
import numpy as np
import onnxruntime as ort
from PIL import Image, ImageOps

MODELS = {
    "PP-LCNet_x1_0_doc_ori_onnx": (
        "7330ab7039123e46af2dc03154b9969aa412c61d",
        "af9a0a4f317ff0709ce752067807f819cb15d883f8ecad89f28df1c6ee2d9c92",
    ),
    "UVDoc_onnx": (
        "3bcf535371727d11e783101f79a504c68848aae3",
        "54cab30dc2cf347b4f3d6971c833b1c3d84f5ef17280f1f6d15796bff20e63d6",
    ),
}
MAX_BYTES = 20 * 1024 * 1024
MAX_PIXELS = 12_500_000


def verified(name, data):
    if hashlib.sha256(data).hexdigest() != MODELS[name][1]:
        raise ValueError("model checksum mismatch")
    return data


def setup(folder):
    folder.mkdir(parents=True, exist_ok=True)
    for name, (revision, _) in MODELS.items():
        url = f"https://huggingface.co/PaddlePaddle/{name}/resolve/{revision}/inference.onnx"
        with urllib.request.urlopen(url, timeout=60) as response:
            data = verified(name, response.read())
        (folder / f"{name}.onnx").write_bytes(data)


def load(folder, name):
    options = ort.SessionOptions()
    options.intra_op_num_threads = 2
    options.log_severity_level = 3
    data = verified(name, (folder / f"{name}.onnx").read_bytes())
    return ort.InferenceSession(data, options, providers=["CPUExecutionProvider"])


def predict(session, pixels):
    tensor = pixels.transpose(2, 0, 1)[None].astype(np.float32)
    result = session.run(None, {session.get_inputs()[0].name: tensor})[0][0]
    if not np.isfinite(result).all():
        raise ValueError("invalid output")
    return result


def correct(data, orient, unwarp, deskew=False):
    with Image.open(io.BytesIO(data), formats=["JPEG", "PNG"]) as source:
        if source.width * source.height > MAX_PIXELS or max(source.size) > 16000:
            raise ValueError("dimensions")
        image = ImageOps.exif_transpose(source).convert("RGB")
    angle = 0
    if orient is not None:
        square = ImageOps.fit(image, (256, 256), method=Image.Resampling.BILINEAR)
        pixels = np.asarray(square.crop((16, 16, 240, 240))) / 255
        scores = predict(orient, (pixels - [.485, .456, .406]) / [.229, .224, .225])
        angle = int(scores.argmax()) * 90
        image = image.rotate(angle, expand=True)
    fine = correction(image) if deskew else 0
    if fine:
        image = image.rotate(fine, Image.Resampling.BICUBIC, expand=True, fillcolor="white")
    if unwarp is not None:
        bgr = np.asarray(image, dtype=np.float32)[:, :, ::-1] / 255
        result = predict(unwarp, bgr).transpose(1, 2, 0)
        rgb = np.rint(result[:, :, ::-1].clip(0, 1) * 255).astype(np.uint8)
        image = Image.fromarray(rgb)
    output = io.BytesIO()
    image.save(output, "PNG")
    return output.getvalue(), (angle, fine)


def optional_model(folder, name):
    try:
        return load(folder, name)
    except Exception as error:
        return "unavailable:" + type(error).__name__


def serve(pipe, folder, orientation, unwarping):
    orient = optional_model(folder, "PP-LCNet_x1_0_doc_ori_onnx") if orientation else None
    unwarp = optional_model(folder, "UVDoc_onnx") if unwarping else None
    idle = int(Path("/proc/self/statm").read_text().split()[1])
    pipe.send(("ready", idle * resource.getpagesize() // 1024))
    while (request := pipe.recv()) is not None:
        data, rotate, rectify, deskew = request
        if rotate and isinstance(orient, str):
            pipe.send((orient, None, None, None))
            continue
        if rectify and isinstance(unwarp, str):
            pipe.send((unwarp, None, None, None))
            continue
        try:
            output, angle = correct(data, orient if rotate else None, unwarp if rectify else None, deskew)
            status = "ok"
        except Exception as error:
            status = type(error).__name__
            output = angle = None
        pipe.send((status, output, angle, resource.getrusage(resource.RUSAGE_SELF).ru_maxrss))


if __name__ == "__main__":
    setup(Path(sys.argv[1]))
