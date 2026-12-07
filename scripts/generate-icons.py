"""Refresh the shipped icons from docs/mascot.png on macOS with Pillow and iconutil."""

import subprocess
import tempfile
from pathlib import Path

from PIL import Image, ImageChops, ImageOps


ROOT = Path(__file__).resolve().parents[1]
DESKTOP = ROOT / "desktop/wails/assets"
WEB = ROOT / "web/public"


def square(image, size):
    # Ignore nearly invisible edge pixels when centering the artwork.
    bounds = image.getchannel("A").point(lambda a: 255 if a >= 128 else 0).getbbox()
    cropped = image.crop(bounds)
    padding = max(1, round(size * 0.035))
    inner = size - 2 * padding
    scaled = ImageOps.contain(cropped, (inner, inner), Image.Resampling.LANCZOS)
    canvas = Image.new("RGBA", (size, size))
    canvas.paste(scaled, ((size - scaled.width) // 2, (size - scaled.height) // 2))
    return canvas


def save_ico(path, frames):
    largest = frames[-1]
    largest.save(path, sizes=[frame.size for frame in frames], append_images=frames[:-1])


def main():
    with Image.open(ROOT / "docs/mascot.png") as original:
        mascot = original.convert("RGBA")
    sizes = (16, 20, 24, 32, 40, 48, 64, 96, 128, 256, 512, 1024)
    icons = {size: square(mascot, size) for size in sizes}

    with tempfile.TemporaryDirectory(dir=DESKTOP) as work:
        stage = Path(work)
        for size, name in [(32, "32x32"), (128, "128x128"), (256, "128x128@2x"), (512, "icon")]:
            icons[size].save(stage / f"{name}.png")
        save_ico(stage / "icon.ico", [icons[size] for size in sizes if size <= 256])
        save_ico(stage / "favicon.ico", [icons[size] for size in (16, 32, 48)])

        # AppKit tints the alpha mask. Dark details get more ink than the pale wool.
        portrait = icons[64]
        ink = ImageOps.grayscale(portrait).point(lambda light: max(48, min(255, 280 - light)))
        template = Image.new("RGBA", portrait.size)
        template.putalpha(ImageChops.multiply(ink, portrait.getchannel("A")))
        template.save(stage / "tray-icon.png")

        iconset = stage / "mascot.iconset"
        iconset.mkdir()
        for size in (16, 32, 128, 256, 512):
            icons[size].save(iconset / f"icon_{size}x{size}.png")
            icons[2 * size].save(iconset / f"icon_{size}x{size}@2x.png")
        subprocess.run(["iconutil", "-c", "icns", iconset, "-o", stage / "icon.icns"], check=True)

        WEB.mkdir(exist_ok=True)
        for icon in stage.iterdir():
            if icon.is_file():
                folder = WEB if icon.name == "favicon.ico" else DESKTOP
                icon.replace(folder / icon.name)


if __name__ == "__main__":
    main()
