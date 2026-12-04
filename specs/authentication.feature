Feature: FIDO2 認証（Discoverable & ID 指定）& セッション API (Authentication & Session)
  Playground ユーザーとして、ID 入力なしの Discoverable Credential (Passkey) 認証と、
  Username 入力後の通常 FIDO2 認証の両方を実行し、セッションライフサイクルと signCount 検証を確認したい。

  Background:
    Given Auth Server が RP ID "mac-mini.example.ts.net" および Origin "https://mac-mini.example.ts.net" で初期化されている
    And ユーザー "alice" が Discoverable Credential "alice-passkey" (signCount: 0, BE: true, BS: true) を保持している
    And ユーザー "alice" が Non-discoverable USB Credential "alice-usb" (signCount: 5, BE: false, BS: false) を保持している

  Scenario: ID 指定なしの Discoverable Credential (Passkey) 認証に成功しセッションが確立される
    When クライアントが POST "/api/auth/login/discoverable/begin" に空の JSON "{}" を送信する
    Then サーバーはステータス 200 を返す
    And レスポンス JSON に文字列 "challengeId" が含まれる
    And レスポンス JSON の "publicKey.allowCredentials" が空である
    When 仮想認証器が "alice-passkey" と "alice" の userHandle、フラグ "UP,UV,BE,BS" を用いて Assertion 応答を生成する
    And クライアントが POST "/api/auth/login/discoverable/finish" にその Assertion 応答と "challengeId" を送信する
    Then サーバーはステータス 200 を返す
    And レスポンスヘッダーに HttpOnly Cookie "session_id" が設定される
    And レスポンス JSON の "user.username" が "alice" である
    And レスポンス JSON の "session.amr" に "fido2" と "uv" が含まれる
    When クライアントが Cookie "session_id" を付与して GET "/api/auth/me" を送信する
    Then サーバーはステータス 200 を返す
    And レスポンス JSON の "user.username" が "alice" である

  Scenario: Username を指定した通常の FIDO2 認証に成功し signCount が更新される
    When クライアントが POST "/api/auth/login/usernamed/begin" に以下の JSON を送信する:
      """
      { "username": "alice", "userVerification": "preferred" }
      """
    Then サーバーはステータス 200 を返す
    And レスポンス JSON の "publicKey.allowCredentials" に "alice-passkey" と "alice-usb" の 2 件が含まれる
    When 仮想 USB 認証器が "alice-usb" とフラグ "UP"、新しい signCount 6 を用いて Assertion 応答を生成する
    And クライアントが POST "/api/auth/login/usernamed/finish" にその Assertion 応答と "challengeId" を送信する
    Then サーバーはステータス 200 を返す
    And レスポンスヘッダーに HttpOnly Cookie "session_id" が設定される
    And レスポンス JSON の "credential.signCount" が 6 である
    And レスポンス JSON の "ceremonyTrace.signCountBefore" が 5 である
    And レスポンス JSON の "ceremonyTrace.signCountAfter" が 6 である

  Scenario: ログアウト実行後にセッションが無効化される
    Given ユーザー "alice" が有効な Cookie "session_id" でログイン済みである
    When クライアントが Cookie "session_id" を付与して POST "/api/auth/logout" を送信する
    Then サーバーはステータス 204 を返す
    When クライアントが同じ Cookie "session_id" を付与して GET "/api/auth/me" を送信する
    Then サーバーはステータス 401 を返す
    And レスポンス JSON の "error.code" が "unauthorized" である

  Scenario: 未登録の Username で ID 指定認証を開始した場合に 404 を返す
    When クライアントが POST "/api/auth/login/usernamed/begin" に以下の JSON を送信する:
      """
      { "username": "unknown-user" }
      """
    Then サーバーはステータス 404 を返す
    And レスポンス JSON の "error.code" が "user_not_found" である

  Scenario: 同一 challengeId の再利用（リプレイ攻撃）を拒否する
    Given クライアントが "alice" の ID 指定認証を開始して "challengeId" を取得している
    And クライアントがその "challengeId" で POST "/api/auth/login/usernamed/finish" を 1 回成功させている
    When クライアントが同じ "challengeId" で再度 POST "/api/auth/login/usernamed/finish" を送信する
    Then サーバーはステータス 400 を返す
    And レスポンス JSON の "error.code" が "invalid_or_expired_challenge" である

  Scenario: signCount が巻き戻った Assertion をクローン検知として拒否し警告フラグを記録する
    Given クライアントが "alice" の ID 指定認証を開始して "challengeId" を取得している
    When 仮想 USB 認証器が "alice-usb" で前回値以下の signCount 5 を持つ Assertion 応答を生成する
    And クライアントが POST "/api/auth/login/usernamed/finish" にその Assertion 応答と "challengeId" を送信する
    Then サーバーはステータス 400 を返す
    And レスポンス JSON の "error.code" が "clone_detected" である
    And DB 上の Credential "alice-usb" の "cloneWarning" が true に更新されている
