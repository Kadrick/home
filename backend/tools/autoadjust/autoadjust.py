"""내 편집을 배우는 자동 보정 (AUTOADJUST=command).

서버가 이 스크립트를 한 번 띄워 두고, 표준 입력으로 JSON 요청을 한 줄씩 보낸다.
응답은 표준 출력에 JSON 한 줄. 로그는 표준 오류로만 쓴다 (표준 출력은 응답 전용).

  추천:  {"id":1,"op":"suggest","image":"/abs/a.jpg","baseline":{"brightness":0.1,...},"tags":["category:cosplay",...]}
     →  {"id":1,"adjust":{...},"extra":{"exposure":0.12,...},"method":"personal-v1","samples":42}
  학습:  {"id":2,"op":"train","samples":[{"image":"/abs/a.jpg","baseline":{...},"target":{...},"extra":{...},"tags":[...]}]}
     →  {"id":2,"samples":41,"skipped":1,"method":"personal-v1","metrics":{"baselineMae":0.08,"modelMae":0.05,"folds":5}}
  상태:  {"id":3,"op":"status"}
     →  {"id":3,"samples":41,"method":"personal-v1","trainedAt":"...","metrics":{...}}
     (학습·상태의 "tags" 는 모델이 실제로 쓰는 태그. 색만 보는 것보다 나을 때만 있다.
      "subjects" 는 주제마다 배운 편집 수 {"people":13}. 추천의 samples 는 그 사진의 주제에서 배운 수다.
      "tagsKey" 는 학습 때 서버가 보낸 값 그대로. 서버가 태그가 바뀌었는지 알아보는 데 쓴다)
  실패:  {"id":N,"error":"..."}

baseline 은 서버의 기본 자동 보정(auto-levels-v1) 값, target 은 사용자가 저장한 최종 슬라이더 값이다.
extra 는 전문 보정(grade) 값을 "이름: 숫자"로 편 것이다 (0 은 생략, 이름은 서버 imageedit.Grade.Vector).
tags 는 "종류:이름" 글자 그대로 쓴다. 없어도 되고, 없으면 색만으로 추천한다.
모델 파일 위치는 --model 또는 환경 변수 AUTOADJUST_MODEL_PATH (서버가 DATA_DIR/autoadjust/model.json 으로 넣어 준다).

설치:  pip install -r requirements.txt   (numpy, Pillow. GPU·모델 다운로드 필요 없음)
"""

from __future__ import annotations

import argparse
import json
import os
import sys

import numpy as np

import color
import features
from model import PRIORS, Model, extras_to_learn


class Engine:
    def __init__(self, model_path: str, prior: str | None = None):
        self.path = model_path
        self.prior = prior
        self.model = Model.load(model_path, prior)

    def handle(self, req: dict) -> dict:
        op = req.get("op", "suggest")
        if op == "suggest":
            baseline = req.get("baseline") or {}
            feat = features.from_file(req["image"], baseline)
            tags = req.get("tags") or []
            adjust, extra = self.model.suggest(feat, baseline, tags)
            used = self.model.pick(tags)
            return {"adjust": adjust, "extra": extra, "method": used.method(), "samples": used.n}
        if op == "train":
            return self.train(req.get("samples") or [], req.get("tagsKey") or "")
        if op == "status":
            return self.status()
        raise ValueError(f"unknown op {op!r}")

    def train(self, samples: list[dict], tags_key: str = "") -> dict:
        X, Y, extra, tags, skipped = [], [], [], [], 0
        for s in samples:
            try:
                X.append(features.from_file(s["image"], s.get("baseline") or {}))
            except (OSError, KeyError, ValueError) as e:  # 지워졌거나 못 읽는 사진은 건너뛴다
                print(f"autoadjust: skip {s.get('image')}: {e}", file=sys.stderr)
                skipped += 1
                continue
            Y.append(color.to_vector(s.get("target")) - color.to_vector(s.get("baseline")))
            extra.append(s.get("extra") or {})
            tags.append(s.get("tags") or [])
        Xa = np.array(X).reshape(len(X), len(features.NAMES))
        names = extras_to_learn(extra, self.prior)
        E = np.array([[float(e.get(k, 0.0)) for k in names] for e in extra]).reshape(len(Y), len(names))
        Ya = np.hstack([np.array(Y).reshape(len(Y), len(color.KEYS)), E])
        m = Model(self.prior, names).learn(Xa, Ya, tags)
        m.tags_key = tags_key
        m.save(self.path)
        self.model = m
        out = self.status()
        out["skipped"] = skipped
        return out

    def status(self) -> dict:
        m = self.model
        return {
            "samples": m.n,
            "method": m.method(),
            "trainedAt": m.trained_at,
            "metrics": m.metrics,
            "tags": m.tags,
            "subjects": m.subjects,
            "tagsKey": m.tags_key,
        }


def serve(engine: Engine, stdin=sys.stdin, stdout=sys.stdout) -> None:
    for line in stdin:
        line = line.strip()
        if not line:
            continue
        req_id = None
        try:
            req = json.loads(line)
            req_id = req.get("id")
            resp = engine.handle(req)
        except Exception as e:  # noqa: BLE001 - 어떤 오류든 서버에 알려 주고 다음 요청을 받는다
            resp = {"error": f"{type(e).__name__}: {e}"}
        resp["id"] = req_id
        stdout.write(json.dumps(resp, ensure_ascii=False) + "\n")
        stdout.flush()


def main(argv: list[str] | None = None) -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--model", default=os.environ.get("AUTOADJUST_MODEL_PATH", "autoadjust-model.json"))
    p.add_argument(
        "--prior",
        default=os.environ.get("AUTOADJUST_PRIOR") or None,
        choices=sorted(PRIORS),
        help="편집 기록이 적을 때 쓸 기본 성향 (skin-bright: 피부가 보이면 밝고 맑게)",
    )
    args = p.parse_args(argv)
    engine = Engine(args.model, args.prior)
    print(f"autoadjust: ready ({engine.model.method()}, {engine.model.n} samples, model {args.model})", file=sys.stderr)
    serve(engine)


if __name__ == "__main__":
    main()
