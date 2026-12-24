# hftools

한국어 | [English](README.md)

Created by Jioh L. Jung <ziozzang@gmail.com> — [GitHub](https://github.com/ziozzang/hftools)

`hftools`은 Hugging Face의 모델과 데이터셋 리포지터리를 낮은 리소스로 다루는
툴킷입니다. 중단된 다운로드 이어받기와 HTTP Range 분할 다운로드를 지원하며,
리비전을 Git 커밋으로 확정한 뒤 Git blob 또는 Git LFS 해시로 받은 파일을
검증합니다. 여기에 동일한 무결성·오프라인 지향 코어 위에 조사·보안·출처 증명·
유지보수 명령들을 함께 제공합니다.

> 이전 이름은 `hfdown`입니다. 바이너리와 명령은 이제 `hftools`이며, 온디스크
> 메타데이터와 레거시 `.hfdown.json` 설정은 하위 호환을 위해 계속 읽습니다.

## 주요 기능

- 모델 및 데이터셋 리포지터리를 확정된 커밋 SHA 기준으로 다운로드
- 리포 전체 다운로드 또는 대소문자를 구분하지 않는 glob 파일 필터
- 기본 활성화된 이어받기와 HTTP Range 분할 다운로드
- 서버 오류(5xx/429)와 정지·저속 연결에 대한 랜덤 백오프 재시도, 장기 장애용 성공까지 재시도 모드 지원
- 고정 크기 I/O 버퍼 사용; 파일 전체를 메모리에 올리지 않음
- 파일별 Git blob SHA-1 또는 Git LFS SHA-256 검증
- 받은 모든 파일의 raw SHA-256과 SHA-1을 `.sha256`, `.sha1sum`에 저장
- Hub 메타데이터 스냅샷과 누적 업데이트/검증 이력
- 단순 텍스트 목록과 작업별 설정이 가능한 JSON 큐
- 전체 디렉터리 순회 검증과 강제 전수 재해시
- 원격 객체 해시가 바뀐 파일만 받는 증분 업데이트, 리비전 변화 요약 출력,
  상류에서 삭제된 파일 정리 옵션(`--prune`)
- 모델·데이터셋에 더해 **Spaces** 지원(`--type space` / `space` 명령)
- 다운로드 없이 원격 조사: `info`, `ls`, `diff`, `peek`(safetensors/GGUF 헤더를
  Range 한 번으로 읽음)
- Hub 탐색: `search`(모델/데이터셋/스페이스), `refs`(브랜치/태그), `whoami`
- 쓰기 토큰으로 Hub에 게시: 파일/폴더 `upload`(Git LFS 인식, 단일 커밋),
  `repo` 생성/삭제, `tag` 생성/목록/삭제
- 기존 `huggingface-cli login` 토큰 자동 사용
- 단일 파일 받기 `get`(파일 또는 stdout), 모든 다운로드의 `--dry-run`
- pickle/torch 체크포인트의 위험 import 스캔(`scan`)
- 콘텐츠 매니페스트에 대한 ed25519 출처 서명(`sign` / `verify-sig`) — 서명자
  신원과 서명 시각이 서명에 함께 묶이며 verify 시 항상 표시. `~/.hftools` 서명
  신원과 신뢰 키 목록(`key`) 제공
- 저장 도구: `du`, `gc`, 리포 간 하드링크 `dedup`, HF 캐시 `cache-gc`
- 손상 복구 `repair`, 상류 변경 추적 `watch`, 환경 진단 `doctor`
- 오프라인/air-gapped 사용을 위한 Hugging Face 캐시 구조 상호 변환
- 로컬 다운로드를 Hugging Face URL 스킴으로 오프라인 망에 서빙
- bash/zsh/fish 셸 자동완성(`completion`)
- SHA-256 검증을 거쳐 최신 릴리즈로 자기 업데이트(`update`)
- macOS, Windows, Linux의 ARM64/x86-64 정적 바이너리

## 설치 및 빌드

[GitHub Releases](https://github.com/ziozzang/hftools/releases)에서 미리
빌드한 바이너리를 받거나 Go 1.24 이상으로 빌드합니다.

```bash
go install github.com/ziozzang/hftools/cmd/hftools@latest

make build
./hftools version
./hftools --help
```

명령별 옵션은 `hftools help COMMAND` 또는 `hftools COMMAND --help`로 확인합니다.
`hftools --version`, `hftools -v`, `hftools -V`도 버전 별칭으로 지원합니다.

6개 플랫폼 바이너리를 모두 만들려면 다음을 실행합니다.

```bash
make release
```

결과는 `dist/`에 생성됩니다. 릴리스 빌드는 `CGO_ENABLED=0`, `netgo`,
`osusergo`를 사용하며, 빌드 스크립트가 Linux 결과물의 정적 링크 여부도
확인합니다.

## 바이너리 업데이트

```bash
hftools update --check          # 새 릴리즈 존재 여부만 확인
hftools update                  # 다운로드·검증 후 현재 바이너리 교체
hftools update --version v0.8.1 # 특정 릴리즈 태그 설치
```

`update`는 플랫폼에 맞는 빌드를 GitHub 릴리즈에서 받아, 설치 전에 릴리즈의
`SHA256SUMS`와 SHA-256을 대조해 검증한 뒤 실행 중인 바이너리를 그 자리에서
교체하고(Windows에서는 기존 파일을 옆으로 옮김), 새 릴리즈의 노트를 출력합니다.
시스템 디렉터리에 설치돼 있으면 관리자 권한으로 실행하세요. `GITHUB_TOKEN`을
설정하면 API 호출 한도가 올라갑니다.

새 릴리즈가 있으면 명령 실행 뒤에 한 줄 안내를 출력합니다.

```text
hftools 0.9.2 is available (you have 0.9.1). Run 'hftools update' to upgrade.
```

버전 조회는 **백그라운드**에서 수행하며 포그라운드는 절대 기다리지 않으므로,
오프라인/air-gap 환경에서도 명령이 느려지지 않습니다 — 확인은 타임아웃 후 조용히
무시(soft-fail)됩니다. 안내는 캐시된 결과(하루 한 번 갱신)로 출력하며, **출력이
터미널일 때만** 표시하므로 스크립트나 파이프 출력을 방해하지 않습니다. 아무것도
자동 설치하지 않으며 업그레이드는 항상 명시적인 `hftools update`입니다. 현재 확인
상태(최신/업데이트 가능/GitHub 접속 불가)는 `hftools doctor`에서 볼 수 있습니다.
`HFTOOLS_NO_UPDATE_CHECK=1`로 전체 기능을 끌 수 있습니다.

## 인증

기본적으로 `os.Getenv("HF_TOKEN")`으로 토큰을 읽습니다.

```bash
export HF_TOKEN=hf_xxx
hftools d owner/model
```

다른 환경 변수나 직접 입력도 지원합니다.

```bash
hftools d --token-env MY_HF_TOKEN owner/model
hftools d --token hf_xxx owner/model
```

명령행 인자는 셸 기록이나 프로세스 목록에 노출될 수 있으므로 환경 변수
사용을 권장합니다. 토큰은 메타데이터, 체크섬, 설정 파일, 로그에 기록하지
않습니다.

`--token`도 토큰 환경 변수도 없으면, `huggingface_hub` 토큰 파일(`$HF_TOKEN_PATH`,
또는 `$HF_HOME/token`, 기본 `~/.cache/huggingface/token`)을 폴백으로 읽습니다.
따라서 `huggingface-cli login`으로 만든 토큰을 별도 설정 없이 그대로 씁니다.
해석된 토큰이 누구로 인증되는지는 `hftools whoami`로 확인합니다.

## 모델 다운로드

`download`, `dn`, `d`는 같은 명령입니다. 리포 ID와 전체 URL을 모두 받을 수
있습니다. 기본 로컬 디렉터리 이름은 `<owner>_<repo>`입니다.

```bash
hftools download FluidInference/silero-vad-coreml
hftools dn FluidInference/silero-vad-coreml
hftools d https://huggingface.co/FluidInference/silero-vad-coreml
# -> ./FluidInference_silero-vad-coreml/
```

저장 경로와 분할 수를 직접 지정할 수 있습니다.

```bash
hftools d \
  --output ./models/silero-vad \
  --parts 8 \
  --multipart-threshold 64MiB \
  FluidInference/silero-vad-coreml
```

## 데이터셋 다운로드

`dataset`, `ds`는 같은 명령입니다. 데이터셋 ID와 `/datasets/`가 포함된 전체
URL을 모두 지원합니다. 기본 디렉터리 이름 역시 `<owner>_<repo>`입니다.

```bash
hftools dataset lhoestq/demo1
hftools ds https://huggingface.co/datasets/lhoestq/demo1
# -> ./lhoestq_demo1/
```

## 태그, 리비전, 파일 필터

`--revision`에는 브랜치, 태그, 커밋 SHA를 쓸 수 있습니다. `--tag`는 태그를
편하게 지정하는 옵션이며 `--revision`보다 우선합니다.

```bash
hftools d --tag v1.2.0 owner/model
hftools ds --revision 0123456789abcdef owner/dataset
```

`--filter`는 셸 glob 형태로 받을 파일을 선택합니다. 대소문자를 구분하지
않으며, 여러 패턴은 OR 조건입니다. 옵션을 반복하거나 `|`로 연결하거나 두
방식을 함께 쓸 수 있습니다.

```bash
hftools d \
  --filter '*.json|*.parquet|*_q4_?.gguf' \
  owner/model

hftools d \
  --filter '*.json' \
  --filter '*.gguf' \
  owner/model

hftools d \
  --tag Q4-release \
  --filter 'weights/*_q4_?.gguf|tokenizer*.json' \
  owner/model
```

셸이 `*`, `?`, `|`를 먼저 처리하지 않도록 필터를 따옴표로 감싸십시오. `/`가
있는 패턴은 리포 기준 전체 상대 경로에, `/`가 없는 패턴은 모든 디렉터리의
파일명에 적용됩니다. 일치하는 파일이 하나도 없으면 조용히 끝내지 않고
오류로 알립니다.

필터를 사용한 업데이트는 현재 커밋을 다시 확인하되, 선택된 파일 중 원격
객체 해시가 변경된 것만 받습니다. 기존에 관리하던 미선택 파일은 manifest와
체크섬 파일에서 제거하지 않습니다.

## 주요 다운로드 옵션

- `--revision main`: 브랜치, 태그 또는 커밋 SHA
- `--tag TAG`: 태그 이름; `--revision`보다 우선
- `--filter GLOB`: 포함 필터; 반복하거나 `|`로 여러 패턴 지정
- `--parts 4`: 큰 파일의 병렬 Range 수; `1`이면 분할하지 않음
- `--multipart-threshold 64MiB`: 분할 다운로드를 시작할 최소 파일 크기
- `--resume=true`: 호환되는 임시 다운로드 이어받기
- `--buffer-size 1MiB`: 활성 Range 하나가 사용하는 메모리 버퍼
- `--retries 5`: 일시적 오류(5xx, 429, 네트워크)에 대한 Range별·API 요청별 재시도 횟수; `-1`이면 성공할 때까지 재시도. 실제 클라이언트 오류(404, 401, 403)는 재시도하지 않음
- `--retry-min-wait 1` / `--retry-max-wait 300`: 재시도 사이 랜덤 백오프의 하한·상한(초); 대기 시간은 하한에서 상한까지 jitter와 함께 증가하므로, 장애 시 대략 상한의 절반~전체 사이로 안착
- `--stall-timeout 60`: 이 초 이상 진행이 없으면 연결을 끊고 해당 Range를 이어받기로 재시도; `0`이면 정지 감지 비활성화
- `--min-speed 1MiB`: 짧은 측정 구간 평균 속도가 이 값 미만인 Range(연결)를 끊고 이어받기로 재시도; `0`이면 비활성화. `--parts N` 사용 시 연결별 하한이므로 전체 속도는 최대 `N ×` 이 값까지 될 수 있음
- `--min-speed-window 5`: `--min-speed`가 평균을 재는 구간(초); 짧을수록 반응이 빠르지만 순간적 속도 저하에 민감
- `--token-env HF_TOKEN`: 토큰을 담은 환경 변수 이름
- `--token TOKEN`: 토큰 직접 전달

기본 다운로드 버퍼 메모리는 대략 `parts × buffer-size`입니다. 파일은 한 번에
하나씩 처리하며 파일 전체를 메모리에 읽지 않습니다.

## 단순 텍스트 배치 목록

한 줄에 리포 ID 하나를 씁니다. 빈 줄과 공백을 제외한 첫 문자가 `;` 또는 `#`인 줄은
주석으로 무시합니다.

```text
# 내려받을 모델 (';' 주석도 가능)
; 임시 제외할 모델은 앞에 ; 또는 # 을 붙입니다

FluidInference/silero-vad-coreml
openai-community/gpt2
```

모델 목록을 받습니다.

```bash
hftools batch --list models.txt
hftools batch --list models.txt --output-root ./models --continue-on-error
```

같은 형식으로 데이터셋 목록을 받습니다.

```bash
hftools batch --type dataset --list datasets.txt --output-root ./datasets
```

배치 목록 전체에 `--tag`, `--filter`를 적용할 수도 있습니다. 예시는
[`models.example.txt`](models.example.txt)를 참고하십시오.

## JSON 큐

모델과 데이터셋을 섞거나 작업별 옵션이 다르면 JSON 큐를 사용합니다.

```json
{
  "output_root": "./repositories",
  "jobs": [
    {
      "repo": "owner/model",
      "revision": "v2",
      "filters": ["*.json|*_q8_0.gguf"]
    },
    {
      "repo": "owner/dataset",
      "type": "dataset",
      "filters": ["*.parquet"]
    }
  ]
}
```

```bash
hftools batch --queue queue.json
hftools batch --queue queue.json --continue-on-error
```

작업별 상세 옵션은 [`queue.example.json`](queue.example.json)을 참고하십시오.

## 이어받기 동작

이어받기는 기본값으로 활성화되어 있습니다.

- 호환되는 `tmp/<file-key>/state.json`을 발견하면 각 Range의 저장된 위치부터
  이어받습니다.
- 최종 경로에 원격 파일보다 짧은 파일이 있으면 `tmp/`로 옮겨 기존 prefix로
  사용합니다.
- 여러 Range는 하나의 `download.part` 내 각 위치에 직접 기록하므로 파일
  크기만 한 별도 병합 복사본이 필요하지 않습니다.
- 전체 원격 해시가 일치해야 최종 경로로 이동합니다.
- 파일 하나가 성공할 때마다 manifest, `.sha256`, `.sha1sum`을 갱신하므로
  작업이 중단돼도 그때까지 완료한 모든 파일의 체크섬이 남습니다.
- 이어받은 데이터의 해시가 틀리면 같은 실행에서 해당 파일만 0부터 한 번
  다시 받습니다.
- 유효한 manifest 기록이 있고 변경되지 않은 파일은 다시 읽지 않습니다.
- 현재 검증 기록이 없는 파일은 다운로드 여부를 정하기 전에 한 번 검사합니다.
- `--stall-timeout`초 동안 데이터가 오지 않거나, `--min-speed-window`초 평균
  속도가 `--min-speed` 미만인 연결은 끊고 새 연결에서 마지막 수신 위치부터
  이어받습니다.
- 일시적 실패 — 서버 오류(5xx), 요청 제한(429), 네트워크 끊김, 위의 정지/저속
  중단 — 는 Range 다운로드와 메타데이터 API 요청 양쪽에서 랜덤 백오프로
  재시도합니다. `--retries -1`이면 성공할 때까지 재시도하여, 장기 장애(예: 반복
  503)에도 작업을 실패시키지 않고 버팁니다. 실제 클라이언트 오류(404, 401,
  403)는 즉시 종료됩니다. 재시도마다 `... HTTP 503; retrying in 4m12s (resume
  at 128.0 MiB)` 같은 줄이 출력됩니다.
- `--retries` 예산은 *연속* 실패를 셉니다. 조금이라도 진행이 있으면 예산을
  리셋하고 즉시 재연결하므로, 서버가 회복되면 큰 파일도 고정 횟수를 소진하지
  않고 진행되는 한 계속 받습니다.

## 진행률 표시

전송 전에 선택된 파일 전체 계획을 출력합니다.

```text
plan: 42 files • 14.8 GiB total • 35 cached (9.2 GiB) • 7 remaining (5.6 GiB)
```

진행 바에는 현재 파일, 완료/전체 파일 수, 퍼센트, 바이트, 속도가 표시됩니다.
완료 요약에는 캐시된 파일과 용량, 검사로 재사용한 기존 파일, 실제 다운로드한
파일, 네트워크 수신량, 이어받아 재사용한 용량이 나옵니다.

## 검증과 업데이트

기본 검증은 변경되지 않은 파일의 기존 검증 기록을 재사용합니다.

```bash
hftools verify --output ./FluidInference_silero-vad-coreml
```

모든 파일을 강제로 다시 읽거나 관리 중인 리포를 전수 검사할 수 있습니다.

```bash
hftools verify --output ./FluidInference_silero-vad-coreml --force
hftools verify-batch --root ./models --force
hftools status --output ./FluidInference_silero-vad-coreml
```

`verify-batch`는 기본적으로 실패 후에도 다음 디렉터리를 검사합니다. 첫 실패에
중단하려면 `--fail-fast`를 추가합니다.

`verify`와 `verify-batch`는 보안 스캔과 서명 검증을 같은 패스에 묶을 수 있어,
한 번의 명령으로 저장소가 **온전하고, 로드해도 안전하며, 신뢰하는 서명자**의
것임을 증명합니다:

```bash
hftools verify-batch --root ./models --scan --verify-sig
```

`--scan`은 pickle/torch 파일의 위험 import를 검사하고(critical 발견 시 해당
저장소 실패 처리), `--verify-sig`는 각 저장소의 저장된 서명을 검증합니다
(`--pubkey <이름|hex|PEM|파일>`로 고정하거나 신뢰 키 목록에 의존). 긴 스캔·검증은
**Ctrl+C**(터미널에서는 **ESC** / **q**)로 중단할 수 있습니다.

서명 검증은 **누가** 언제 서명했는지를 함께 출력합니다. 그래야 그 내용에 대해
누가 책임을 지는지 감사 추적이 남습니다:

```
  sig: OK 0f4095319cd38e03 (trusted: alice)
       signed by alice@corp.example at 2026-07-17T09:12:44Z
```

서명자 라벨과 서명 시각은 **서명 대상 바이트에 함께 포함**되므로,
`signature.json`에서 둘 중 하나를 고쳐도 조용히 다른 사람 이름으로 둔갑하지
않고 서명 검증 자체가 실패합니다. 라벨은
`hftools key init --signer you@example.com`으로 한 번만 설정하면 됩니다.

**서명자 라벨을 책임 추적에 쓴다면 강제 옵션을 켜십시오.** 스키마 v2 이전의
서명은 라벨을 서명으로 보호하지 않으며, 공격자가 v2 레코드를 v1으로 되돌려
서명자를 위조할 수 있습니다. 그런 레코드도 검증 자체는 통과하며
`UNVERIFIED signer "..." — not covered by the signature`로 표시됩니다. 경고를
사람이 알아채길 기대하는 대신 아예 거부하려면:

```bash
hftools verify --output ./repo --verify-sig --require-signed-identity
hftools verify-batch --root ./models --verify-sig --require-signed-identity
```

`~/.hftools/config.yaml`에 `require_signed_identity: true`를 넣으면 플래그 없이도
항상 강제됩니다. 가장 강력한 통제는 여전히 키 고정(`--pubkey`)이나 신뢰 키 목록
등록입니다 — 라벨과 무관하게 **어떤 키가 서명했는지**를 증명하기 때문입니다.

나중에 같은 다운로드 명령이나 배치 큐를 다시 실행하면 요청 리비전을 새로
확정합니다. Git blob 또는 Git LFS 객체 해시를 비교하여 변경된 파일만 다시
받고, 리포가 어떻게 바뀌었는지도 함께 보고합니다:

```
update: a7121eefebf9 → 71034c5d8bde • 1 new • 1 changed • 8 unchanged • 1 removed upstream
  removed upstream: generation_config.json
note: 1 file(s) removed upstream are still on disk; re-run with --prune to delete them
```

상류에서 삭제된 파일은 매니페스트에서는 빠지지만, `--prune`을 주지 않는 한
디스크에는 남습니다. `--prune`을 주면 삭제되어 디렉터리가 해당 리비전과 정확히
일치하게 됩니다. 삭제 대상은 **이 다운로드가 만든 파일뿐**이라 사용자가 따로
넣어둔 파일은 건드리지 않으며, `--filter` 사용 시에는 필터에서 빠진 파일과
상류에서 삭제된 파일을 구분할 수 없으므로 `--prune`이 동작하지 않습니다.
리비전에 커밋 SHA를 직접 지정하면 그 커밋에 고정됩니다.

## 오프라인 사용과 Hugging Face 캐시

air-gapped 환경을 위해, 다운로드를 hftools의 평면(flat) 구조와 `huggingface_hub`
캐시 구조 사이에서 상호 변환할 수 있습니다. 그러면 Python 라이브러리
(`transformers`, `diffusers`, `datasets` 등)가 오프라인으로 로드할 수 있습니다.

```bash
# 평면 다운로드 -> HF 캐시 (blobs + snapshot 심링크 + refs)
hftools cache-export --output ./owner_model --cache ~/.cache/huggingface/hub

# HF 캐시 스냅샷 -> 평면 다운로드 디렉터리 (모든 파일 해시·검증)
hftools cache-import --repo owner/model --cache ~/.cache/huggingface/hub --output ./owner_model
```

- `cache-export`는 manifest를 읽어 `models--owner--model/{blobs,snapshots/<commit>,refs}`
  를 만듭니다. blob 이름은 Hugging Face etag — LFS는 SHA-256, 일반 파일은
  git blob SHA-1 — 이며 hftools이 이미 갖고 있어 재해싱하지 않습니다. blob은
  기본적으로 원본에서 하드링크(`--copy`로 복사)하고, snapshot은 상대 심링크이며
  심링크가 불가한 환경(예: Windows)에서는 복사로 폴백합니다.
- `cache-import`는 `refs/<revision>`에서 커밋을 확정한 뒤, 각 snapshot 파일을
  해시하여 content-addressed blob 이름과 대조하므로 손상된 전송을 잡아냅니다.
  새 manifest, `.sha256`, `.sha1sum`을 기록하여 결과가 곧바로 `verify` 가능한
  hftools 디렉터리가 됩니다.
- `--cache` 기본값은 `$HF_HUB_CACHE` → `$HF_HOME/hub` → `~/.cache/huggingface/hub`
  순입니다. 데이터셋은 `--type dataset`.

내보낸 캐시를 오프라인으로 쓰려면 HF 라이브러리가 그 위치를 보게 하고 네트워크를
끕니다:

```bash
export HF_HOME=/path/to/huggingface        # hub/ 의 상위 디렉터리
export HF_HUB_OFFLINE=1 TRANSFORMERS_OFFLINE=1
```

관련 캐시 유틸리티:

- `hftools cache-list --cache DIR` — 캐시에 저장된 리포지터리 목록 표시.
- `hftools cache-verify --cache DIR [--repo OWNER/NAME]` — 각 blob을 재해시하여
  content-addressed 이름과 대조. manifest가 없어도 되므로 air-gap으로 반입한
  캐시를 그 자체로 검증할 수 있습니다.
- `hftools cache-import-batch --cache DIR --output-root OUT` — 캐시의 모든
  리포지터리를 평면 디렉터리로 한 번에 가져오기. import는 재개 가능 — 이미
  올바르게 존재하는 파일은 다시 복사하지 않고 재사용합니다.
- `hftools cache-export --archive repo.tar` — 내보낸 리포지터리의 `.tar` 번들(및
  `repo.tar.sha256`)을 함께 생성하여 물리 매체로 전송. 캐시 루트 아래에 풀면
  바로 사용 가능합니다.

## 오프라인 망에 서빙 (미러)

격리된 망에서 한 호스트를 미러로 띄우면, 다른 머신이 hftools(또는 Hugging Face
URL 스킴을 쓰는 클라이언트)으로 그 미러에서 받을 수 있습니다:

```bash
# 미러 호스트 (./repos 아래에 hftools 다운로드 디렉터리들 보유):
hftools serve --root ./repos --addr 0.0.0.0:8080

# 같은 망의 다른 머신:
hftools download --endpoint http://mirror-host:8080 owner/model
```

`serve`는 `--root` 아래의 모든 hftools 저장소(각각 `.metadata/manifest.json`을 가진
디렉터리)를 색인하고, Hub 메타데이터 API와 Range를 지원하는 `resolve` 엔드포인트를
로컬 파일에서 응답합니다. 따라서 Range 요청·이어받기·재시도/정지 로직이 그대로
동작합니다. 각 저장소가 받아진 리비전(브랜치/태그 이름 또는 커밋)으로 서빙하며,
`--token-env VAR`로 `Authorization: Bearer <VAR 값>`를 요구할 수 있습니다. `/`에서
탐색용 인덱스를, `/health`에서 상태 확인을 제공합니다.

## Hub 조사·탐색

```bash
hftools info owner/model              # 요약: 파일 수·크기·LFS·gated·태그
hftools ls --long owner/model         # 파일별 크기와 LFS 표시
hftools ls --filter '*.safetensors' owner/model
hftools refs owner/model              # 브랜치와 태그
hftools peek owner/model model.safetensors   # 텐서 수·dtype·파라미터
hftools diff --output ./owner_model   # 로컬 다운로드와 원격 비교
hftools download --dry-run owner/model

hftools search --limit 10 --filter text-generation llama   # 모델 검색
hftools search --type dataset squad                        # 데이터셋 검색
hftools whoami                        # 토큰이 누구로 인증되는지
```

`peek`는 HTTP Range 한 번으로 파일 헤더만 읽어, 수 GB짜리 safetensors/GGUF
체크포인트도 몇 MB만 받아 텐서 수·dtype·shape·총 파라미터를 보고합니다. `info`,
`ls`, `refs`, `diff`, `du`, `peek`, `search`, `scan`은 모두 `--json` 출력을
지원합니다.

Spaces는 리포 타입이 적용되는 모든 곳에서 지원합니다 — 조사 명령에 `--type space`를
주거나 `space` 명령으로 받습니다.

```bash
hftools space gradio/hello_world
hftools info --type space gradio/hello_world
```

## 단일 파일 받기

```bash
hftools get owner/model config.json                 # -> ./config.json (검증됨)
hftools get owner/model config.json -o -            # stdout으로
```

`get`(별칭 `cat`)은 커밋을 확정하고 파일 하나만 받아 Hub 해시로 검증한 뒤 씁니다.

## Hub에 게시(업로드)

Hub 쓰기에는 **write** 권한 토큰이 필요합니다(<https://huggingface.co/settings/tokens>
에서 발급 후 `huggingface-cli login` 또는 `$HF_TOKEN` 설정). 플래그는 위치 인자보다
앞에 와야 합니다.

```bash
# 폴더를 재귀적으로 한 번의 커밋으로 업로드; 큰 파일은 Git LFS로 전송.
hftools upload --message "add weights" owner/model ./local_dir

# 파일 하나 업로드(리포 내 경로/이름 변경 가능).
hftools upload --path-in-repo config.json owner/model ./config.json

# Hub에 연결하지 않고 무엇이 올라갈지 미리보기.
hftools upload --dry-run owner/model ./local_dir

# 리포가 없으면 먼저 생성.
hftools upload --create --private owner/model ./local_dir

# 리포와 태그 관리.
hftools repo create --private owner/model
hftools repo delete owner/model --yes           # 영구 삭제; --yes 필수
hftools tag create --message "release" owner/model v1.0
hftools tag list owner/model
hftools tag delete owner/model v1.0 --yes
```

`upload`은 각 파일을 Hub의 preupload 엔드포인트로 분류하고, LFS 객체를
SHA-256과 함께(basic 또는 multipart) 전송한 뒤, 전부를 하나의 NDJSON 커밋으로
확정합니다. 작은 파일은 인라인으로 포함되며 `.git`과 hftools 메타데이터 디렉터리는
제외됩니다. 디렉터리 인자 하나는 그 내용을 `--path-in-repo` 아래로 올리고, 파일
하나는 `--path-in-repo`(없으면 파일명)로, 여러 파일 인자는 각각
`--path-in-repo/<파일명>`으로 올립니다. 파괴적 작업(`repo delete`, `tag delete`)은
`--yes`가 필요합니다.

## 체크포인트 보안 스캔

```bash
hftools scan ./owner_model            # 다운로드 디렉터리 스캔
hftools scan pytorch_model.bin        # 파일 하나 스캔
```

`scan`은 `.bin`/`.pt`/`.pth`/`.ckpt`/`.pkl` 파일(torch zip 포함)의 pickle 옵코드
스트림을 **언피클 없이** 정적으로 훑어, 로드 시 코드 실행을 가능케 하는 import
참조(`os`, `subprocess`, `builtins.eval` 등)를 표시합니다. 위험(critical) import가
있으면 0이 아닌 종료 코드를 반환합니다. 이는 보조 휴리스틱일 뿐 보증이 아니므로,
출처가 불확실한 체크포인트는 신뢰하지 마세요.

## 출처 증명 서명

해시는 다운로드가 온전함을 증명하고, 서명은 누가 만들었는지를 증명합니다 —
air gap을 건너 전달할 때 유용합니다.

hftools는 사용자별 서명 신원을 `~/.hftools`에 보관합니다(`HFTOOLS_HOME`으로 경로
변경 가능): ed25519 개인키(`signing.key`, 권한 0600), 공개키(`signing.pub`), 그리고
서명자 라벨과 신뢰하는 공개키 목록을 담은 `config.yaml`입니다.

```bash
# 서명자 — 첫 `sign` 실행 시 ~/.hftools가 자동 생성됩니다:
hftools sign --output ./owner_model --signer you@example.com
hftools key show                       # 내 공개키 + 지문(fingerprint) 출력
hftools key export --out mykey.pem     # 별도 경로로 배포할 공개키

# 수신자 — 서명자의 키를 이름으로 한 번만 신뢰 등록:
hftools key trust alice <hex-또는-키파일>
hftools verify-sig --output ./owner_model          # 신뢰 키를 자동 인식
hftools verify-sig --output ./owner_model --pubkey alice   # 또는 명시적으로 고정
```

`sign`은 저장소의 콘텐츠 주소 매니페스트 `.sha256`을 ed25519로 서명하고, 분리
서명을 `.metadata/signature.json`과 `.sha256.sig`에 저장합니다(공개키는 서명 안에
함께 담겨 이동합니다). `--key`를 주지 않으면 `~/.hftools` 신원을 사용하며 첫 실행 시
자동 생성합니다.

`verify-sig`는 항상 서명자의 공개키와 SHA-256 지문을 보여줍니다. 그 키가
`config.yaml`의 신뢰 목록에 있거나(또는 `--pubkey`로 이름·hex·PEM·파일을 지정하면)
**출처(provenance)**까지 증명합니다. 일치가 없으면 서명 이후 내용이 바뀌지 않았다는
**무결성(integrity)**만 증명하며, 지문을 보여줘 `hftools key trust`로 신뢰할지
판단할 수 있게 합니다.

### 자동 서명

`auto_sign`을 켜면 `download`·`dataset`·`space`·`batch`·`verify`/`verify-batch`가
`.sha256` 매니페스트를 기록하는 순간 자동으로 저장소를 서명합니다 — 별도 `sign`
단계가 필요 없습니다:

```bash
hftools key init --signer you@example.com --auto-sign   # config.yaml auto_sign: true 설정
hftools batch --list models.txt                          # 각 저장소가 내려받는 즉시 서명됨
hftools verify-batch --root ./repos                       # 검증 통과 시 재서명
hftools download owner/model --sign=false                 # 이번 실행만 제외
```

`--sign` / `--sign=false`로 실행마다 config 기본값을 덮어쓸 수 있습니다. 첫 사용 시
신원(키 + `config.yaml`)이 자동 생성됩니다.

신원은 `hftools key`로 관리합니다: `init`, `show`, `export`, `trust`, `untrust`,
`list`, `path`.

## 저장·유지보수

```bash
hftools du --root ./repos --by-type          # 리포/확장자별 디스크 사용량
hftools gc --root ./repos --tmp --orphans    # 정리(기본 dry run; --yes로 삭제)
hftools dedup --root ./repos --yes           # 리포 간 동일 파일 하드링크
hftools cache-gc --cache ~/.cache/huggingface/hub   # 미참조 HF 캐시 blob 제거
hftools repair --output ./owner_model        # 심층 검증 후 불량 파일 재다운로드
hftools watch --interval 600 owner/model     # 주기적으로 상류 변경 반영
hftools doctor                               # 환경/네트워크/파일시스템 진단
```

`gc`, `dedup`, `cache-gc`는 기본이 dry run이며 `--yes`로만 삭제합니다. `dedup`은
기록된 SHA-256이 같은 바이트 동일 파일을 하드링크하여(토크나이저/설정을 공유하는
모델 패밀리 등) 한 벌만 저장합니다. 파일시스템이 다른 쌍은 건너뜁니다.

## 셸 자동완성

```bash
hftools completion bash > /etc/bash_completion.d/hftools
hftools completion zsh  > "${fpath[1]}/_hftools"
hftools completion fish > ~/.config/fish/completions/hftools.fish
```

## 저장 구조

```text
<repository-directory>/
├── <downloaded files>
├── .sha256
├── .sha1sum
├── .metadata/
│   ├── manifest.json
│   ├── repository.json
│   ├── repository-history.jsonl
│   └── verification-history.jsonl
└── tmp/                         # 다운로드가 끝나지 않았을 때만 존재
    └── <file-key>/
        ├── download.part
        └── state.json
```

`tmp/`는 의도적으로 숨김 디렉터리가 아닙니다. `tmp/`, `.metadata/`,
`.sha256`, `.sha1sum`은 `hftools` 전용 경로이며 원격 리포에 같은 경로가
있으면 충돌 방지를 위해 중단합니다. 예전 `hfdown-metadata/`, `.hfdown/`, `.metadata/tmp/`,
`.hfdown/partials/` 구조는 자동으로 이전합니다.

## 해시와 메타데이터 정책

- 다운로드 전에 요청 리비전을 커밋 SHA로 확정합니다.
- 모든 파일 URL에 확정된 커밋을 사용합니다.
- 일반 Git 파일은 Git blob SHA-1(`blob <size>\0<content>`)로 검사합니다.
- Git LFS 파일은 Hub가 제공한 LFS SHA-256으로 검사합니다.
- 관리하는 모든 로컬 파일에 raw-content SHA-256과 SHA-1도 별도로 기록합니다.
- `.sha1sum`의 raw SHA-1은 Git 객체 헤더까지 포함해 계산하는 Git blob SHA-1과
  다르며, Git blob SHA-1은 manifest에 별도로 기록합니다.

다운로드 또는 검증 성공 후 두 파일은 표준 coreutils 형식으로 저장됩니다.

```bash
cd ./FluidInference_silero-vad-coreml
sha256sum -c .sha256
sha1sum -c .sha1sum
```

`.metadata/repository.json`은 최신 Hub API 응답, 리포 종류, 요청 리비전,
확정 커밋, 조회 시각, 생성 시각, Hub 최종 수정 시각을 저장합니다.
`repository-history.jsonl`에는 메타데이터 확인 이력을 누적합니다.
`manifest.json`에는 원격/로컬 해시와 검증 상태를,
`verification-history.jsonl`에는 검증 실행 요약을 저장합니다.

## 설정 파일

현재 디렉터리에 `.hfdown.json`이 있으면 자동으로 읽습니다. 다른 파일은
`--config FILE`로 선택합니다. 명령행의 단일 값 옵션은 설정 파일보다
우선합니다.

```json
{
  "endpoint": "https://huggingface.co",
  "revision": "main",
  "output": "",
  "filters": ["*.json|*.gguf"],
  "parts": 4,
  "multipart_threshold": 67108864,
  "buffer_size": 1048576,
  "retries": 5,
  "retry_min_wait_seconds": 1,
  "retry_max_wait_seconds": 300,
  "timeout_seconds": 30,
  "stall_timeout_seconds": 60,
  "min_speed": 0,
  "min_speed_window_seconds": 5,
  "resume": true,
  "token_env": "HF_TOKEN"
}
```

설정 파일에는 토큰을 저장하지 말고 `token_env` 또는 `--token`을 사용하십시오.

## 라이선스

MIT. [`LICENSE`](LICENSE)를 참고하십시오.
