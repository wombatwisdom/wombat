package nats

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/redpanda-data/benthos/v4/public/service"
)

const (
	NATSUserCreds = `-----BEGIN NATS USER JWT-----
eyJ0eXAiOiJKV1QiLCJhbGciOiJlZDI1NTE5LW5rZXkifQ.eyJqdGkiOiJZMzMzT0c1SlFOVzZXU01DNUlMQjY0Uk5UR0hSRExBM1RTNFJGQ1JaMkU3NElYTzVBTU5BIiwiaWF0IjoxNjYxNzkzMjIxLCJpc3MiOiJBQTRJS1VNN0xVTlZLMlNUQ1lWN0lJWlZTWFdBWEhVUEE1RUI1SjNQQ0Y0V1pOSVFUSk1aMlpWTiIsIm5hbWUiOiJ0ZXN0Iiwic3ViIjoiVUE0RkxNRFQySVZNWEQ2SVZVRjRPRFk3UTRTSVBSU0kzVFRLN1ZMR0hFVFNDVUI0SEczQlRYWUUiLCJuYXRzIjp7InB1YiI6e30sInN1YiI6e30sInN1YnMiOi0xLCJkYXRhIjotMSwicGF5bG9hZCI6LTEsImlzc3Vlcl9hY2NvdW50IjoiQURJQjZKNk40SUNTVlZWWDMzRlc3U1FERlZaSEtLQlhJM05YUkYzWk41WEs1UDI3NVYyWFVKUU4iLCJ0eXBlIjoidXNlciIsInZlcnNpb24iOjJ9fQ.o11HW6FXVDi8cTA2OcWzYZz3tfiFpDqRNlDEZM0nNg47klTfSBkDW9eTTUC_EsZfaEOpCcy1cafPmBo4vpw_AA
------END NATS USER JWT------

************************* IMPORTANT *************************
NKEY Seed printed below can be used to sign and prove identity.
NKEYs are sensitive and should be treated as secrets.

-----BEGIN USER NKEY SEED-----
SUABRFVRZW4YPTRCQOFZKF45ISHYBPRXPUV7NHHZJVF3D3M2HLZLDKIJ2U
------END USER NKEY SEED------

*************************************************************`

	NATSUserJWT = "eyJ0eXAiOiJKV1QiLCJhbGciOiJlZDI1NTE5LW5rZXkifQ.eyJqdGkiOiJZMzMzT0c1SlFOVzZXU01DNUlMQjY0Uk5UR0hSRExBM1RTNFJGQ1JaMkU3NElYTzVBTU5BIiwiaWF0IjoxNjYxNzkzMjIxLCJpc3MiOiJBQTRJS1VNN0xVTlZLMlNUQ1lWN0lJWlZTWFdBWEhVUEE1RUI1SjNQQ0Y0V1pOSVFUSk1aMlpWTiIsIm5hbWUiOiJ0ZXN0Iiwic3ViIjoiVUE0RkxNRFQySVZNWEQ2SVZVRjRPRFk3UTRTSVBSU0kzVFRLN1ZMR0hFVFNDVUI0SEczQlRYWUUiLCJuYXRzIjp7InB1YiI6e30sInN1YiI6e30sInN1YnMiOi0xLCJkYXRhIjotMSwicGF5bG9hZCI6LTEsImlzc3Vlcl9hY2NvdW50IjoiQURJQjZKNk40SUNTVlZWWDMzRlc3U1FERlZaSEtLQlhJM05YUkYzWk41WEs1UDI3NVYyWFVKUU4iLCJ0eXBlIjoidXNlciIsInZlcnNpb24iOjJ9fQ.o11HW6FXVDi8cTA2OcWzYZz3tfiFpDqRNlDEZM0nNg47klTfSBkDW9eTTUC_EsZfaEOpCcy1cafPmBo4vpw_AA"
)

func TestNatsAuthConfToOptions(t *testing.T) {
	conf := authConfig{}
	conf.UserCredentialsFile = "user.creds"

	fs := fstest.MapFS{
		"user.creds": {
			Data: []byte(NATSUserCreds),
		},
	}

	options := &nats.Options{}
	optFns := authConfToOptions(conf, service.NewFS(fs))
	for _, fn := range optFns {
		err := fn(options)
		assert.NoError(t, err)
	}

	jwt, err := options.UserJWT()
	assert.NoError(t, err)
	assert.Equal(t, NATSUserJWT, jwt)

	nonce := []byte("that's noncense")
	kp, err := nkeys.ParseDecoratedNKey([]byte(NATSUserCreds))
	assert.NoError(t, err)

	sig, err := kp.Sign(nonce)
	assert.NoError(t, err)

	sigResult, err := options.SignatureCB(nonce)
	assert.NoError(t, err)

	assert.Equal(t, sig, sigResult)
}

// nats-server 2.15+ verifies post-quantum (ML-DSA) nonce signatures under the
// client auth context, so every auth option must sign with it for those keys,
// while Ed25519 keys keep signing without a context.
func TestNatsAuthNonceSignature(t *testing.T) {
	const credsFmt = "-----BEGIN NATS USER JWT-----\n%s\n------END NATS USER JWT------\n\n" +
		"-----BEGIN USER NKEY SEED-----\n%s\n------END USER NKEY SEED------\n"
	const userJWT = "header.payload.signature"
	nonce := []byte("that's noncense")

	for _, alg := range []nkeys.Alg{nkeys.AlgEd25519, nkeys.AlgMLDSA44} {
		kp, err := nkeys.CreatePairWithAlg(nkeys.PrefixByteUser, alg)
		require.NoError(t, err)
		seed, err := kp.Seed()
		require.NoError(t, err)
		pub, err := kp.PublicKey()
		require.NoError(t, err)

		seedFile := filepath.Join(t.TempDir(), "user.nk")
		require.NoError(t, os.WriteFile(seedFile, seed, 0o600))
		fs := service.NewFS(fstest.MapFS{
			"user.creds": {Data: []byte(fmt.Sprintf(credsFmt, userJWT, seed))},
		})

		tests := []struct {
			name string
			conf authConfig
		}{
			{name: "nkey_file", conf: authConfig{NKeyFile: seedFile}},
			{name: "user_credentials_file", conf: authConfig{UserCredentialsFile: "user.creds"}},
			{name: "user_jwt_and_seed", conf: authConfig{UserJWT: userJWT, UserNkeySeed: string(seed)}},
		}
		for _, tt := range tests {
			t.Run(alg.String()+"/"+tt.name, func(t *testing.T) {
				options := &nats.Options{}
				for _, fn := range authConfToOptions(tt.conf, fs) {
					require.NoError(t, fn(options))
				}
				if tt.conf.NKeyFile != "" {
					assert.Equal(t, pub, options.Nkey)
				}

				sig, err := options.SignatureCB(nonce)
				require.NoError(t, err)

				if alg.IsPostQuantum() {
					assert.NoError(t, kp.VerifyWithContext(nonce, sig, nkeys.ContextClientAuthNonceV1))
					assert.Error(t, kp.Verify(nonce, sig), "must not sign with an empty context")
				} else {
					assert.NoError(t, kp.Verify(nonce, sig))
				}
			})
		}
	}
}

func TestNatsAuthNkeyErrors(t *testing.T) {
	dir := t.TempDir()
	writeSeed := func(name string, prefix nkeys.PrefixByte, alg nkeys.Alg) string {
		kp, err := nkeys.CreatePairWithAlg(prefix, alg)
		require.NoError(t, err)
		seed, err := kp.Seed()
		require.NoError(t, err)
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, seed, 0o600))
		return path
	}
	accountSeed := writeSeed("account.nk", nkeys.PrefixByteAccount, nkeys.AlgMLDSA44)
	removedSeed := writeSeed("removed.nk", nkeys.PrefixByteUser, nkeys.AlgMLDSA44)

	tests := []struct {
		name       string
		conf       authConfig
		beforeSign func()
		optionErr  string
		signErr    string
	}{
		{
			name:      "nkey_file does not exist",
			conf:      authConfig{NKeyFile: filepath.Join(dir, "missing.nk")},
			optionErr: "nats: open ",
		},
		{
			name:      "nkey_file is not a user seed",
			conf:      authConfig{NKeyFile: accountSeed},
			optionErr: "nats: Not a valid nkey user seed",
		},
		{
			name:       "nkey_file removed before signing",
			conf:       authConfig{NKeyFile: removedSeed},
			beforeSign: func() { require.NoError(t, os.Remove(removedSeed)) },
			signErr:    "unable to extract key pair from file",
		},
		{
			name:    "user_nkey_seed is invalid",
			conf:    authConfig{UserJWT: "header.payload.signature", UserNkeySeed: "SUNOTASEED"},
			signErr: "unable to extract key pair from seed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			options := &nats.Options{}
			var optErr error
			for _, fn := range authConfToOptions(tt.conf, nil) {
				if err := fn(options); err != nil {
					optErr = err
				}
			}
			if tt.optionErr != "" {
				assert.ErrorContains(t, optErr, tt.optionErr)
				return
			}
			require.NoError(t, optErr)

			if tt.beforeSign != nil {
				tt.beforeSign()
			}
			_, err := options.SignatureCB([]byte("that's noncense"))
			assert.ErrorContains(t, err, tt.signErr)
		})
	}
}
