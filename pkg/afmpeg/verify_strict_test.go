package afmpeg

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"io"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/signing-openpgp/openpgpkey"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"
)

// signing-openpgp refuses a user ID packet in the signature and a SHA-224
// signature, both of which go/signing v0.15.2 accepted, and the Release-Note
// for the move says so. The armour rule is older, and is pinned beside them.
// Each refusal has a control built the same way that must load, so a
// malformed test signature cannot pass for a refused one.
func TestVerifyRelease_StricterSignatureRules(t *testing.T) {
	t.Parallel()

	priv, pub := testSigningKey(t)
	trust := mustTrust(t, pub)

	// One bundle for every case: buildChecksums ranges over a map, so two
	// bundles can carry checksums.txt in different orders.
	base := validBundle(t, priv, pub, VariantLGPL)
	checksums := base.checksums
	original := dearmour(t, base.signature)

	verifyWith := func(sig []byte) error {
		b := base
		b.signature = sig

		_, err := verifyRelease(b, "n8.1.2-4", string(VariantLGPL), trust)

		return err
	}

	cases := []struct {
		name   string
		sig    []byte
		loaded bool
	}{
		{"a hand-built SHA-256 signature loads", rearmour(t, "PGP SIGNATURE", handSign(t, priv, crypto.SHA256, checksums)), true},
		{"a hand-built SHA-224 signature is refused", rearmour(t, "PGP SIGNATURE", handSign(t, priv, crypto.SHA224, checksums)), false},
		{"a re-armoured signature loads", rearmour(t, "PGP SIGNATURE", original), true},
		{"a signature in PGP MESSAGE armour is refused", rearmour(t, "PGP MESSAGE", original), false},
		{"a user ID packet after the signature is refused", rearmour(t, "PGP SIGNATURE", append(bytes.Clone(original), userIDPacket(t)...)), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := verifyWith(tc.sig)

			switch {
			case tc.loaded && err != nil:
				t.Fatalf("want the release to load, got %v", err)
			case !tc.loaded && !errors.Is(err, verify.ErrSignatureInvalid):
				t.Fatalf("want ErrSignatureInvalid, got %v", err)
			}
		})
	}
}

// handSign builds a detached binary signature packet with the given hash.
// go-crypto's writers never choose SHA-224 for an RSA key, so the packet is
// assembled directly.
func handSign(t *testing.T, priv *rsa.PrivateKey, hash crypto.Hash, msg []byte) []byte {
	t.Helper()

	entity, err := openpgpkey.Entity(priv, "ffmpeg-wasi Release", "ffmpeg-wasi-release@phpboyscout.uk", testKeyEpoch)
	if err != nil {
		t.Fatalf("entity: %v", err)
	}

	sig := &packet.Signature{
		Version:      entity.PrivateKey.Version,
		SigType:      packet.SigTypeBinary,
		PubKeyAlgo:   entity.PrivateKey.PubKeyAlgo,
		Hash:         hash,
		CreationTime: testKeyEpoch,
		IssuerKeyId:  &entity.PrivateKey.KeyId,
	}

	h, err := sig.PrepareSign(nil)
	if err != nil {
		t.Fatalf("prepare %v signature: %v", hash, err)
	}

	h.Write(msg)

	if err := sig.Sign(h, entity.PrivateKey, nil); err != nil {
		t.Fatalf("sign: %v", err)
	}

	var raw bytes.Buffer
	if err := sig.Serialize(&raw); err != nil {
		t.Fatalf("serialise signature: %v", err)
	}

	return raw.Bytes()
}

func userIDPacket(t *testing.T) []byte {
	t.Helper()

	var b bytes.Buffer
	if err := packet.NewUserId("mallory", "", "mallory@example.com").Serialize(&b); err != nil {
		t.Fatalf("serialise user ID: %v", err)
	}

	return b.Bytes()
}

func dearmour(t *testing.T, armoured []byte) []byte {
	t.Helper()

	block, err := armor.Decode(bytes.NewReader(armoured))
	if err != nil {
		t.Fatalf("dearmour: %v", err)
	}

	raw, err := io.ReadAll(block.Body)
	if err != nil {
		t.Fatalf("read armour body: %v", err)
	}

	return raw
}

func rearmour(t *testing.T, blockType string, raw []byte) []byte {
	t.Helper()

	var out bytes.Buffer

	w, err := armor.Encode(&out, blockType, nil)
	if err != nil {
		t.Fatalf("armour: %v", err)
	}

	if _, err := w.Write(raw); err != nil {
		t.Fatalf("armour write: %v", err)
	}

	if err := w.Close(); err != nil {
		t.Fatalf("armour close: %v", err)
	}

	return out.Bytes()
}
