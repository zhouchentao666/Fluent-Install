"""根据 verify_YYYY-MM-DD.zip 生成 verify.json（加密容器）。

关键设计：verify.json 中的验证码哈希【全部来自 zip 内的 code.txt】，
而不是重新随机生成。因此本脚本产出的 verify.json 与 zip 必然一一对应，
不会再出现“软件显示验证码错误 / verify.json 与 zip 不匹配”的问题。

每日条目格式（解密后的明文 JSON）：
  {
    "days": [
      {"date": "2026-09-25", "code_hash": "<sha256(6位码)>", "url": "<网盘链接>"},
      ...
    ]
  }

网盘链接来源（优先级）：
  1) 同目录 urls.json：{ "YYYY-MM-DD": "https://...", ... }
  2) 否则取 zip 内的 link.txt

默认同时写入:
  - scripts/verify.json                （本地/中转）
  - ../../Account/verify.json          （与 GitCode 部署文件保持一致，避免两份漂移）

用法:
  python gen_verify_json.py                       # 从 zip + urls.json 生成，并同步 Account/
  python gen_verify_json.py --out other.json      # 只写到指定文件
  python gen_verify_json.py --no-deploy           # 只写 scripts/verify.json，不同步 Account/
"""

import base64
import glob
import hashlib
import json
import os
import sys
import zipfile
from datetime import datetime, timezone

from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import padding
from cryptography.hazmat.primitives.ciphers.aead import AESGCM

# ---- 与 Go 后端 account_box.go 相同的嵌入式私钥 ----
PRIVATE_KEY_PEM = """-----BEGIN PRIVATE KEY-----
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
57RjyRNhZGjd79bf0zBZ6lov
-----END PRIVATE KEY-----"""

OUT_DIR = os.path.dirname(__file__) or "."
DEFAULT_DEPLOY = os.path.normpath(os.path.join(OUT_DIR, "..", "..", "Account", "verify.json"))


def device_id_of(public_pem: str) -> str:
    """设备 ID = 公钥指纹前 16 位十六进制，与 Go 端一致"""
    digest = hashlib.sha256(public_pem.strip().encode("utf-8")).hexdigest()
    return digest[:16]


def read_zips() -> list[tuple[str, str, str | None]]:
    """从 verify_YYYY-MM-DD.zip 读取 (date, code, link_or_None)，按日期升序返回。"""
    zips = sorted(glob.glob(os.path.join(OUT_DIR, "verify_*.zip")))
    if not zips:
        raise SystemExit("未找到任何 verify_*.zip，请先运行 gen_verify_zips.py")

    urls_file = os.path.join(OUT_DIR, "urls.json")
    urls_map: dict = {}
    if os.path.exists(urls_file):
        with open(urls_file, "r", encoding="utf-8") as f:
            urls_map = json.load(f)
        print(f"已读取 urls.json（{len(urls_map)} 条链接）")

    entries = []  # (date, code, link)
    for zp in zips:
        label = os.path.basename(zp)[len("verify_"):-len(".zip")]
        with zipfile.ZipFile(zp) as zf:
            code = zf.read("code.txt").decode("utf-8").strip()
            link = urls_map.get(label)
            if link is None:
                try:
                    link = zf.read("link.txt").decode("utf-8").strip() or None
                except KeyError:
                    link = None
        entries.append((label, code, link))

    entries.sort(key=lambda e: e[0])
    return entries


def main():
    out_path = os.path.join(OUT_DIR, "verify.json")
    deploy = True

    args = sys.argv[1:]
    i = 0
    while i < len(args):
        a = args[i]
        if a == "--out" and i + 1 < len(args):
            out_path = args[i + 1]
            deploy = False
            i += 2
        elif a == "--no-deploy":
            deploy = False
            i += 1
        else:
            i += 1

    entries = read_zips()

    days = []
    for date_label, code, link in entries:
        if not link:
            raise SystemExit(f"日期 {date_label} 缺少网盘链接：请在 urls.json 提供或给 zip 写入 link.txt")
        days.append({
            "date": date_label,
            "code_hash": hashlib.sha256(code.encode("utf-8")).hexdigest(),
            "url": link,
        })

    private_key = serialization.load_pem_private_key(
        PRIVATE_KEY_PEM.encode("utf-8"), password=None
    )
    public_pem = private_key.public_key().public_bytes(
        encoding=serialization.Encoding.PEM,
        format=serialization.PublicFormat.SubjectPublicKeyInfo,
    ).decode("utf-8")
    device_id = device_id_of(public_pem)

    data_key = os.urandom(32)
    wrapped_key = private_key.public_key().encrypt(
        data_key,
        padding.OAEP(
            mgf=padding.MGF1(algorithm=hashes.SHA256()),
            algorithm=hashes.SHA256(),
            label=None,
        ),
    )

    plaintext = json.dumps({"days": days}, ensure_ascii=False).encode("utf-8")

    now_utc = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    alg = "RSA-OAEP-SHA256+AES-256-GCM"
    aad = json.dumps(
        {"v": 2, "alg": alg, "version": 1, "updated_at": now_utc},
        sort_keys=True, ensure_ascii=False,
    ).encode("utf-8")
    nonce = os.urandom(12)
    ciphertext = AESGCM(data_key).encrypt(nonce, plaintext, aad)

    container = {
        "v": 2,
        "alg": alg,
        "version": 1,
        "updated_at": now_utc,
        "nonce": base64.b64encode(nonce).decode("ascii"),
        "ciphertext": base64.b64encode(ciphertext).decode("ascii"),
        "recipients": {device_id: base64.b64encode(wrapped_key).decode("ascii")},
    }

    os.makedirs(os.path.dirname(out_path), exist_ok=True)
    with open(out_path, "w", encoding="utf-8") as f:
        json.dump(container, f, ensure_ascii=False, indent=2)

    print(f"verify.json -> {out_path}  (设备ID: {device_id}, 天数: {len(days)})")

    if deploy:
        os.makedirs(os.path.dirname(DEFAULT_DEPLOY), exist_ok=True)
        with open(DEFAULT_DEPLOY, "w", encoding="utf-8") as f:
            json.dump(container, f, ensure_ascii=False, indent=2)
        print(f"verify.json -> {DEFAULT_DEPLOY}  （已同步部署文件，避免两份漂移）")


if __name__ == "__main__":
    main()
