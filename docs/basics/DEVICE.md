# Setting up your phone or computer

You can read and write at an outpost without setting anything up. Join its Wi-Fi, open its address, and start.

Setting up takes about five minutes, once for each outpost, or once for the whole town if its outposts share a certificate. Afterwards your device can:

- open the outpost like an app, also when you are far away from it
- sign in with a fingerprint, face or PIN instead of a password
- keep what you send private from others on the network

If someone nearby has done it before, ask them to sit with you. It is easier with two.

## 1. Open the outpost

1. Join the Wi-Fi of the outpost, or the network it is on. Your phone may say that there is no Internet. Stay connected anyway.
2. Open your browser, and type `http://outpost.local:8080` in the address bar. Type all of it, with `http://` in front.
3. If that does not open, ask for the number address, such as `http://192.168.1.5:8080`.

Then open **Set up this device** in the menu. It shows the steps for your device, and ticks them off. It stays in the menu, so you can also do this later.

## 2. Accept the certificate

A website on the Internet proves who it is with a certificate from a company. An outpost has no Internet, so it makes its own, and you tell your device once that you trust it.

On the **Set up this device** page, press **Download the certificate**. The file is a **certificate authority**, which devices also call a **CA** or a **root certificate**. If yours offers several kinds, choose that one. It does not work as a personal, user or client certificate. Then:

| Device | What to do |
| --- | --- |
| Android | Open Settings and search for **CA certificate**. Tap **CA certificate**, not the ones for VPN, apps or Wi-Fi. Tap **Install anyway**, and choose `outpost-ca.crt` from your downloads. |
| Firefox on Android | Easier in Chrome. To stay with Firefox, do the step for Android first. Then open **Settings**, **About Firefox**, and tap the logo five times. Go back to **Settings**, open **Secret Settings**, and turn on **Use third party CA certificates**. Close Firefox completely afterwards. |
| iPhone or iPad | Use Safari. Open Settings, tap **Profile Downloaded**, and install it. Then go to **General**, **About**, **Certificate Trust Settings**, and turn it on. |
| Windows | Open the file and choose **Install Certificate**, **Current User**, **Place all certificates in the following store**, and then **Trusted Root Certification Authorities**. |
| Mac | Open the file. In Keychain Access, open the certificate, and under **Trust** choose **Always Trust**. |
| Linux or Chromebook | In the browser's settings, search for **certificates**, and open **Manage certificates**. It opens at **Your certificates**, which is the wrong place. Choose **Authorities**, and import the file there. Newer versions have **Trusted certificates** under **Installed by you**. |
| Firefox on a computer | In the settings, search for **certificates**, press **View Certificates**, choose the **Authorities** tab, not **Your Certificates**, and import the file there. |

Your device may warn that someone could watch your network. The certificate of an outpost only works for private networks and the outpost's own names, so it cannot be used for your bank or your mail. Only accept one from an outpost that you know.

## 3. Open the secure address

Go back to **Set up this device**. When your device trusts the certificate, the page shows the secure address of the outpost. Open it, and bookmark it. It starts with `https://`, and no other outpost has it.

The outposts of a town may share one certificate. Then the page says so, and step 2 is already done at every other outpost there.

**If the browser shows a warning, do not go on.** It means that step 2 is not finished. Going past the warning leaves the app and passkeys broken, and can confuse the browser later.

## 4. Add the app

- **Android:** open the browser's menu, and choose **Install app** or **Add to Home screen**.
- **iPhone or iPad:** in Safari, tap **Share**, then **Add to Home Screen**.
- **Computer:** look for an install button in the address bar, or use a bookmark.

Then open **Offline** in the menu, and choose what to keep. Do this while you are near the outpost.

## 5. Make an account, if you like

With an account, your posts carry your name on every device you use. Choose a username, and your device offers to make a passkey. Write the recovery code on paper.

## Try it

Turn off the Wi-Fi, and open the app. The Library and the Board should still open. If they do, you are ready.

## When it does not work

| What you see | What to do |
| --- | --- |
| The address does not open | See that you are on the right Wi-Fi. Turn off mobile data for a moment. Type `http://` in front, because some browsers try `https://` by themselves. |
| Names that end in `.local` never open | Some older phones cannot find them. Use the number address. The app works there, but passkeys do not, so choose a password. |
| It still says that the device does not trust the certificate | Close the browser completely, and open it again. On an iPhone, look at **Certificate Trust Settings** once more. |
| The browser says that the file cannot be imported, or that a private key is missing | It was imported as your own certificate. Choose **Authorities** first, and import it there. |
| It worked before, and now there is a warning | The outpost may have a new name or a new certificate. Do step 2 again. |
| A passkey does not work | It only works at the address where you made it. Sign in with your password or recovery code, then add a passkey here. |
| Saved pages are gone | They stay at the address where you saved them. Save them again at the secure address. |

## Stop trusting an outpost

Remove the certificate in the same settings where you added it. On an iPhone, it is under **General**, **VPN & Device Management**.
