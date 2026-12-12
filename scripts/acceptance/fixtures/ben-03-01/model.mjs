import { createServer } from 'node:http';
import { setTimeout as delay } from 'node:timers/promises';

const markerPattern = /BENTO_A01_[0-9a-f-]{36}/g;
createServer(async (request, response) => {
    if (request.method !== 'POST' || request.url?.split('?')[0] !== '/v1/messages') {
        response.writeHead(404).end();
        return;
    }

    let body = '';
    let marker;
    try {
        for await (const chunk of request) {
            body += chunk;
            if (body.length > 1024 * 1024) {
                response.writeHead(413).end();
                return;
            }
        }
        const message = JSON.parse(body).messages.findLast(item => item.role === 'user');
        marker = [...JSON.stringify(message?.content ?? '').matchAll(markerPattern)].at(-1)?.[0];
    } catch {
        response.writeHead(400).end();
        return;
    }
    if (!marker) {
        response.writeHead(422).end();
        return;
    }

    response.writeHead(200, { 'Content-Type': 'text/event-stream' });
    const emit = (type, fields = {}) => response.write(`event: ${type}\ndata: ${JSON.stringify({ type, ...fields })}\n\n`);
    emit('message_start', { message: {
        id: 'msg_fixture', type: 'message', role: 'assistant', model: 'fixture', content: [],
        stop_reason: null, usage: { input_tokens: 3, output_tokens: 0 },
    } });
    emit('content_block_start', { index: 0, content_block: { type: 'text', text: '' } });
    emit('content_block_delta', { index: 0, delta: { type: 'text_delta', text: 'Fixture reply ' + marker } });
    await delay(150);
    emit('content_block_delta', { index: 0, delta: { type: 'text_delta', text: ' is complete.' } });
    emit('content_block_stop', { index: 0 });
    emit('message_delta', { delta: { stop_reason: 'end_turn', stop_sequence: null }, usage: { output_tokens: 12 } });
    emit('message_stop');
    response.end();
}).listen(8787, '0.0.0.0');
