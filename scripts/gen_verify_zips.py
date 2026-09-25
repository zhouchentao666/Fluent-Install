"""生成 30 天的每日验证码 zip 文件（verify_YYYY-MM-DD.zip）。

每个 zip 内含：
  - code.txt   6 位随机验证码（这是“分发的验证码”，用户凭此码通过校验）
  - link.txt   当天的网盘链接（来自 urls.json，可选）

同时产出 codes.txt（人类可读对照表，【切勿上传】）。

本脚本只负责“生成验证码 zip”，不再生成 verify.json。
verify.json 由 gen_verify_json.py 从本脚本产出的 zip 读取验证码来生成，
从而保证 verify.json 与 zip 永远一一对应、不会再次漂移。

用法:
  python gen_verify_zips.py                  # 随机生成 30 天验证码 + 写入 zip
  python gen_verify_zips.py --urls urls.json # 同时使用 urls.json 中的每日链接写入 link.txt
"""

import json
import os
import random
import sys
import zipfile
from datetime import datetime, timedelta

OUT_DIR = os.path.dirname(__file__) or "."


def random_code() -> str:
    """生成随机 6 位数字验证码"""
    return str(random.randint(100000, 999999))


def load_urls(path: str) -> dict:
    with open(path, "r", encoding="utf-8") as f:
        return json.load(f)


def main():
    urls_map: dict = {}
    if len(sys.argv) > 1 and sys.argv[1] == "--urls" and len(sys.argv) > 2:
        urls_map = load_urls(sys.argv[2])

    codes: list[str] = []
    labels: list[str] = []
    print("=" * 50)
    print("生成 30 天验证码 zip")
    if urls_map:
        print(f"网盘链接: {len(urls_map)} 个")
    print("=" * 50)

    for day_offset in range(30):
        code = random_code()
        date_label = (datetime.now() + timedelta(days=day_offset)).strftime("%Y-%m-%d")
        labels.append(date_label)
        codes.append(code)

        zip_name = os.path.join(OUT_DIR, f"verify_{date_label}.zip")
        with zipfile.ZipFile(zip_name, "w", zipfile.ZIP_DEFLATED) as zf:
            zf.writestr("code.txt", code)
            if date_label in urls_map:
                zf.writestr("link.txt", urls_map[date_label])

        link_info = f" + 链接" if date_label in urls_map else ""
        print(f"  {date_label}  验证码: {code}{link_info}  ->  {zip_name}")

    # 验证码对照表（切勿上传！）
    codes_path = os.path.join(OUT_DIR, "codes.txt")
    with open(codes_path, "w", encoding="utf-8") as f:
        f.write("验证码对照表（勿上传！）\n")
        f.write("=" * 40 + "\n")
        for label, code in zip(labels, codes):
            f.write(f"{label}: {code}\n")

    print(f"\n验证码对照: {codes_path}  （请勿上传，仅本地留底）")
    print("下一步: 把 30 个 zip 上传网盘，拿到 30 个链接后写进 urls.json，")
    print("        再运行 gen_verify_json.py 生成匹配的 verify.json")


if __name__ == "__main__":
    random.seed()
    main()
