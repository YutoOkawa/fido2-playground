Feature: Storage Inspector API (Backend Storage & FIDO2 Registration Inspection)
  Playground 運用者として、PostgreSQL に保存された Users・Credentials・待機中 Challenges・Sessions・Ceremony ログを
  Frontend から確認し、登録済み Credential のニックネーム変更や削除を行いたい。

  Background:
    Given Auth Server が初期化されておりデータベースが空である

  Scenario: DB 内の Users・Credentials・Active Challenges・Sessions の一覧を一括取得する
    Given ユーザー "alice" が Credential "alice-usb" (COSE ES256, nickname: "YubiKey 5C", isDiscoverable: false, signCount: 1) を登録済みである
    And ユーザー "alice" が有効なログインセッションを 1 件保持している
    And ユーザー "alice" が新しい登録 Ceremony の begin のみを実行し未完了の Challenge が 1 件存在する
    When クライアントが GET "/api/inspector/overview" を送信する
    Then サーバーはステータス 200 を返す
    And レスポンス JSON の "users" に username "alice" および Base64URL 形式の "userHandle" を持つレコードが 1 件含まれる
    And レスポンス JSON の "credentials" に以下の属性を持つレコードが 1 件含まれる:
      | nickname   | coseAlgorithm | isDiscoverable | signCount |
      | YubiKey 5C | ES256         | false          | 1         |
    And レスポンス JSON の "activeChallenges" に ceremonyType "registration" のレコードが 1 件含まれる
    And レスポンス JSON の "activeSessions" にユーザー "alice" のセッションが 1 件含まれる

  Scenario: Ceremony 監査イベントログを時系列で取得する
    Given ユーザー "alice" が登録完了イベントとログイン完了イベントを記録済みである
    When クライアントが GET "/api/inspector/events?limit=10" を送信する
    Then サーバーはステータス 200 を返す
    And レスポンス JSON の "events" に新しい順で 2 件のイベントが含まれる
    And 各イベントの "ceremonyDetail" にデコード済みの flags 情報が含まれる

  Scenario: 登録済み Credential のニックネーム変更と削除を行う
    Given ユーザー "alice" が ID "{credId}"・nickname "Old Name" の Credential を保持している
    When クライアントが PATCH "/api/inspector/credentials/{credId}" に以下の JSON を送信する:
      """
      { "nickname": "Main Security Key" }
      """
    Then サーバーはステータス 200 を返す
    And レスポンス JSON の "nickname" が "Main Security Key" である
    When クライアントが DELETE "/api/inspector/credentials/{credId}" を送信する
    Then サーバーはステータス 204 を返す
    When クライアントが再度 DELETE "/api/inspector/credentials/{credId}" を送信する
    Then サーバーはステータス 404 を返す
    And レスポンス JSON の "error.code" が "credential_not_found" である
