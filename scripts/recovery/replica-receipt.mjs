// B acceptance: a second, independently keyed medium must acknowledge the same deletion.
import assert from 'node:assert/strict';
import { createPublicKey, verify } from 'node:crypto';

export function receiptBody(source, binding, operation, disposedAt) {
    return JSON.stringify([source, operation, binding.workspace, binding.volume, binding.bindingVersion,
        binding.version, binding.handle, binding.sha256, binding.retainUntil, disposedAt]);
}

export function verifyReceipt(peer, binding, operation, receipt, now) {
    const key = createPublicKey(peer.publicKey);
    assert.equal(key.asymmetricKeyType, 'ed25519');
    const { disposedAt, signature } = receipt;
    assert.equal(new Date(disposedAt).toISOString(), disposedAt);
    assert(disposedAt >= binding.retainUntil && disposedAt <= now, 'Replica receipt outside retention window');
    const body = receiptBody(peer.source, binding, operation, disposedAt);
    assert(verify(null, Buffer.from(body), key, Buffer.from(signature, 'base64')), 'Wrong replica receipt');
    return disposedAt;
}
