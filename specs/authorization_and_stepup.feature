Feature: Web サービス JWT 認可・RBAC・FIDO2 Step-up 認証 API
  認証済みユーザーとして、FIDO2 セッションから JWT Access Token を取得して Application Server の保護 API を呼び出し、
  ロールベース認可（RBAC）および機密操作時の Step-up 認証（UV=required 再認証）を検証したい。

  Background:
    Given Auth Server が GET "/.well-known/jwks.json" で署名検証用の公開鍵セットを公開している
    And App Server が Auth Server の JWKS エンドポイントを用いて Bearer JWT を検証するよう構成されている
    And ユーザー "alice" (role: "user") が Credential "alice-usb" を保持している
    And ユーザー "admin-bob" (role: "admin") が Credential "bob-passkey" を保持している

  Scenario: ログイン済みセッションから JWT を取得し App Server の一般保護 API にアクセスする
    Given ユーザー "alice" がフラグ "UP"（UV なし）でログインし Cookie "session_id" を保持している
    When クライアントが Cookie "session_id" を付与して Auth Server の POST "/api/auth/token" を送信する
    Then Auth Server はステータス 200 を返す
    And レスポンス JSON に role "user" および amr ["fido2"] クレームを持つ署名済み JWT "accessToken" が含まれる
    When クライアントがヘッダー "Authorization: Bearer {accessToken}" を付与して App Server の GET "/api/app/profile" を送信する
    Then App Server はステータス 200 を返す
    And レスポンス JSON の "username" が "alice" である

  Scenario: 一般ユーザーが Admin 専用 API を呼び出すと 403 で拒否され Admin ロールは許可される
    Given ユーザー "alice" が role "user" の有効な JWT を保持している
    And ユーザー "admin-bob" が role "admin" の有効な JWT を保持している
    When クライアントが "alice" の JWT で App Server の GET "/api/app/admin/audit" を送信する
    Then App Server はステータス 403 を返す
    And レスポンス JSON の "error.code" が "insufficient_role" である
    When クライアントが "admin-bob" の JWT で App Server の GET "/api/app/admin/audit" を送信する
    Then App Server はステータス 200 を返す

  Scenario: 機密操作 API で Step-up 認証（UV=required）が要求され再認証後に実行が許可される
    Given ユーザー "alice" が UV なし（amr: ["fido2"]）でログインし Cookie "session_id" と初期 JWT を保持している
    When クライアントが初期 JWT で App Server の POST "/api/app/sensitive-action" を送信する
    Then App Server はステータス 403 を返す
    And レスポンス JSON の "error.code" が "step_up_required" である
    When クライアントが Cookie "session_id" を付与して Auth Server の POST "/api/auth/step-up/begin" を送信する
    Then Auth Server はステータス 200 を返す
    And レスポンス JSON の "publicKey.userVerification" が "required" である
    And レスポンス JSON の "publicKey.allowCredentials" に "alice-usb" が含まれる
    When 仮想認証器が "alice-usb" とフラグ "UP,UV" を用いて Step-up Challenge に署名する
    And クライアントが Cookie "session_id" を付与して Auth Server の POST "/api/auth/step-up/finish" を送信する
    Then Auth Server はステータス 200 を返す
    And レスポンス JSON に amr に "fido2" と "uv" を含む昇格済み JWT "accessToken" が含まれる
    When クライアントがその昇格済み JWT で App Server の POST "/api/app/sensitive-action" を送信する
    Then App Server はステータス 200 を返す
