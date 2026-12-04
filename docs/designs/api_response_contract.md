# Server Response Level 共通 HTTP API 契約

本ドキュメントは、各タスクの BDD 仕様（`specs/*.feature`）で共通適用される HTTP レスポンス形式およびエラーコード契約を定義します。

---

## 1. Content-Type & エンコーディング規約
- すべての JSON API は `Content-Type: application/json; charset=utf-8` を返す（`204 No Content` を除く）。
- WebAuthn のバイナリ値（`challenge`, `user.id`, `credential.id`, `authenticatorData`, `clientDataJSON`, `attestationObject`, `signature`, `userHandle`）はすべて **Base64URL（パディング `=` なし、RFC 4648 Section 5）** で送受信する。

---

## 2. 共通エラーレスポンス構造
エラー時は以下の単一フォーマットで返却し、仕様外のフォールバックは行わない（Fail-fast）。

```json
{
  "error": {
    "code": "invalid_or_expired_challenge",
    "message": "Challenge session not found or expired"
  }
}
```

| HTTP Status | `error.code` | 発生条件 | 関連ドメイン |
| :---: | :--- | :--- | :--- |
| `400` | `invalid_request` | 必須フィールド欠落・不正なオプション列挙値 | Registration, Authentication, Inspector |
| `400` | `invalid_or_expired_challenge` | 未存在・有効期限切れ・消費済み `challengeId` の指定 | Registration, Authentication, Step-up |
| `400` | `webauthn_verification_failed` | Attestation / Assertion の署名・Origin・RP ID・UV 要件の検証失敗 | Registration, Authentication, Step-up |
| `400` | `clone_detected` | 認証器の `sign_count` が前回記録値以下（0 を除く）でクローンが検知された場合 | Authentication |
| `401` | `unauthorized` | 未ログイン、セッション期限切れ、または無効な Bearer JWT | Session, Authorization |
| `403` | `insufficient_role` | 要求ロール（例: `admin`）を満たさない場合 | Authorization (RBAC) |
| `403` | `step_up_required` | 機密操作に対し直近の `UV=true` 再認証（Step-up）が不足している場合 | Authorization (Step-up) |
| `404` | `user_not_found` | ID 指定認証で対象ユーザーが存在しない場合 | Authentication |
| `404` | `credential_not_found` | Inspector 操作で指定した Credential ID が存在しない場合 | Inspector |
| `409` | `credential_already_exists` | 既に登録済みの `credential_id` が再登録された場合 | Registration |
