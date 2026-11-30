import { registerPlainText } from '@lexical/plain-text';
import { createEditor } from 'lexical';
import { useId, useLayoutEffect, useState } from 'react';
import { ComposerContentEditable } from './dsh/composer-content-editable.tsx';

export const maxTaskPromptLength = 8000;

export function TaskComposer({
    label,
    enabled,
    onChange,
}: {
    label: string;
    enabled: boolean;
    onChange: (value: string) => void;
}) {
    const labelId = useId();
    const [editor] = useState(() => createEditor({ namespace: 'bento-task' }));
    useLayoutEffect(() => {
        const unregisterPlainText = registerPlainText(editor);
        const unregisterListener = editor.registerTextContentListener(onChange);
        return () => {
            unregisterListener();
            unregisterPlainText();
        };
    }, [editor, onChange]);

    return (
        <div>
            <span id={labelId} className="text-sm font-medium">
                {label}
            </span>
            <ComposerContentEditable
                editor={editor}
                editable={enabled}
                aria-labelledby={labelId}
                className="mt-1 min-h-24 rounded-lg border border-zinc-300 p-2.5 text-sm whitespace-pre-wrap break-words aria-disabled:bg-zinc-50"
            />
        </div>
    );
}
