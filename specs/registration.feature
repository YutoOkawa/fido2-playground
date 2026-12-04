Feature: FIDO2 Identity & Credential 登録 API (Registration / Attestation)
  Playground ユーザーとして、WebAuthn オプション（residentKey / userVerification / attachment / attestation）を明示的に指定して
  Discoverable Credential (Passkey) や通常の FIDO2 Credential を登録し、サーバー応答と永続化メタデータを確認したい。

  Background:
    Given Auth Server が RP ID "mac-mini.example.ts.net" および Origin "https://mac-mini.example.ts.net" で初期化されている
    And データベースが空である

  Scenario: 新規ユーザーが Discoverable Credential (Passkey) を登録する
    When クライアントが POST "/api/auth/register/begin" に以下の JSON を送信する:
      """
      {
        "username": "alice",
        "displayName": "Alice",
        "nickname": "iPhone Passkey",
        "residentKey": "required",
        "userVerification": "required",
        "authenticatorAttachment": "unspecified",
        "attestation": "none"
      }
      """
    Then サーバーはステータス 200 を返す
    And レスポンス JSON に文字列 "challengeId" が含まれる
    And レスポンス JSON の "publicKey.rp.id" が "mac-mini.example.ts.net" である
    And レスポンス JSON の "publicKey.user.name" が "alice" である
    And レスポンス JSON の "publicKey.user.id" を Base64URL デコードすると "alice" を含まない 64 バイトのランダム値である
    And レスポンス JSON の "publicKey.authenticatorSelection.residentKey" が "required" である
    And レスポンス JSON の "publicKey.authenticatorSelection.requireResidentKey" が true である
    And レスポンス JSON の "publicKey.authenticatorSelection.userVerification" が "required" である
    And レスポンス JSON の "publicKey.attestation" が "none" である
    When 仮想認証器がフラグ "UP,UV,BE,BS,AT" および transports "hybrid,internal" で Attestation 応答を生成する
    And クライアントが POST "/api/auth/register/finish" に生成した Attestation 応答と "challengeId" を送信する
    Then サーバーはステータス 201 を返す
    And レスポンス JSON の "credential.nickname" が "iPhone Passkey" である
    And レスポンス JSON の "credential.isDiscoverable" が true である
    And レスポンス JSON の "credential.backupEligible" が true である
    And レスポンス JSON の "credential.backupState" が true である
    And レスポンス JSON の "credential.transports" に "hybrid" と "internal" が含まれる
    And レスポンス JSON の "ceremonyTrace.flags" が以下と一致する:
      """
      { "up": true, "uv": true, "be": true, "bs": true, "at": true, "ed": false }
      """

  Scenario: 既存ユーザーが2つ目の認証器として Non-discoverable な USB Security Key を追加登録する
    Given ユーザー "alice" が既に Credential "cred-1" を登録済みである
    When クライアントが POST "/api/auth/register/begin" に以下の JSON を送信する:
      """
      {
        "username": "alice",
        "displayName": "Alice",
        "nickname": "YubiKey 5C NFC",
        "residentKey": "discouraged",
        "userVerification": "preferred",
        "authenticatorAttachment": "cross-platform",
        "attestation": "direct"
      }
      """
    Then サーバーはステータス 200 を返す
    And レスポンス JSON の "publicKey.authenticatorSelection.residentKey" が "discouraged" である
    And レスポンス JSON の "publicKey.authenticatorSelection.authenticatorAttachment" が "cross-platform" である
    And レスポンス JSON の "publicKey.attestation" が "direct" である
    And 二重登録防止のためレスポンス JSON の "publicKey.excludeCredentials" に "cred-1" が含まれる
    When 仮想 USB 認証器がフラグ "UP,AT"・signCount 1・transports "usb" で Attestation 応答を生成する
    And クライアントが POST "/api/auth/register/finish" に生成した Attestation 応答と "challengeId" を送信する
    Then サーバーはステータス 201 を返す
    And レスポンス JSON の "credential.isDiscoverable" が false である
    And レスポンス JSON の "credential.backupEligible" が false である
    And レスポンス JSON の "credential.signCount" が 1 である
    And レスポンス JSON の "credential.transports" に "usb" が含まれる

  Scenario: 期限切れまたは消費済みの challengeId による登録完了リクエストを拒否する
    Given クライアントが "bob" の登録開始を行い "challengeId" を取得している
    And その "challengeId" が有効期限切れになっている
    When クライアントが POST "/api/auth/register/finish" に有効な Attestation 応答とその "challengeId" を送信する
    Then サーバーはステータス 400 を返す
    And レスポンス JSON の "error.code" が "invalid_or_expired_challenge" である

  Scenario: 不正な Origin を持つ Attestation 応答を拒否し失敗イベントを記録する
    Given クライアントが "charlie" の登録開始を行い "challengeId" を取得している
    When 仮想認証器が不正な Origin "https://evil.example.com" 向けの Attestation 応答を生成する
    And クライアントが POST "/api/auth/register/finish" にその Attestation 応答と "challengeId" を送信する
    Then サーバーはステータス 400 を返す
    And レスポンス JSON の "error.code" が "webauthn_verification_failed" である
    And 監査イベント一覧に eventType "register_finish" かつ status "failure" のレコードが記録されている
