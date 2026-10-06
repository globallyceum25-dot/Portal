# LGH Single Sign-On (in-house)

Lyceum Connect is the company's sign-in server. Staff accounts live in the
Portal's Supabase project (`kxxwtebxkrvdlqyljkzu`). Other LGH apps show a
**Sign in with LGH** button. Someone already signed in to the portal is sent
straight back to the app, signed in, without typing a password again.

It uses Supabase's built-in OAuth 2.1 / OpenID Connect server plus custom
OIDC providers. Both are free on the Free plan, and no Microsoft or other
outside identity service is involved.

```
App (e.g. HR Pulse)                 Portal (portal.lgh.lk)             Portal Supabase Auth
  "Sign in with LGH" ──► authorize ───────────────────────────────────► /auth/v1/oauth/authorize
                                       oauth-consent.html ◄──────────── ?authorization_id=…
                                       (login.html first if signed out)
                                       Continue ──► approveAuthorization
  ◄────────────── code ───────────────────────────────────────────────── redirect to app callback
  app's Supabase exchanges the code → user signed in to the app
```

## 1. One-time setup (Portal project, Supabase Dashboard)

1. **Authentication → URL Configuration → Site URL:** `https://portal.lgh.lk`
2. **Authentication → OAuth Server:** enable it, then set **Authorization Path** to
   `/oauth-consent.html`. Supabase sends people to Site URL + path.
3. **Authentication → Sign In / Providers:**
   - Turn **off** anonymous sign-ins.
   - Under Email, turn **on** "Confirm email".
   - When every staff account exists, turn **off** "Allow new users to sign up" and
     create accounts from Authentication → Users. The portal hides its
     "Create an account" link automatically when sign-up is off.

The project already signs tokens with ES256, which ID tokens require, so the
JWT keys need no change.

## 2. Connect an app (repeat per app)

**a. Register the app in the Portal project.** Go to Authentication → OAuth Apps → New:
- **Name:** what staff will see on the approval screen, e.g. `Nextgen HR Pulse`
- **Type:** Confidential
- **Redirect URI:** the app's own Supabase callback, `https://<app-project-ref>.supabase.co/auth/v1/callback`

Copy the **Client ID** and **Client Secret**. The secret is shown only once.

**b. Add LGH as a provider in the app's Supabase project.** Go to
Authentication → Sign In / Providers → Custom Providers → New Provider →
**Auto-discovery (OIDC)**:
- **Identifier:** `custom:lgh`
- **Client ID / Secret:** the values from step (a)
- **Issuer URL:** `https://kxxwtebxkrvdlqyljkzu.supabase.co/auth/v1`
- **Scopes:** `openid email profile`

Also add the app's own URLs under that project's Authentication → URL
Configuration → Redirect URLs.

**c. Add the button in the app:**

```js
await supabase.auth.signInWithOAuth({
  provider: 'custom:lgh',
  options: { redirectTo: window.location.origin + '/' },
});
```

Apps not built on Supabase can use any OpenID Connect client library with the
issuer URL above and the client ID and secret from step (a).

## Notes

- **Approval screen:** staff see it the first time they use each app; Supabase
  remembers their approval after that.
- **Sign-out:** signing out of an app doesn't sign the person out of the
  portal, and the reverse is also true.
- **Free-plan limits:** each app project can have up to 3 custom providers. Users
  who sign in through LGH count toward the Portal project's monthly active users.
- **Roles:** an app gets the person's identity (id, email, name). Roles and
  permissions are still decided inside each app.
