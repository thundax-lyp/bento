import {
    ApiError,
    createTask,
    taskListQuery,
    taskUrl,
} from '@workspace-web/api.ts';
import { Button, Notice } from '@workspace-web/ui.tsx';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useNavigate } from 'react-router';

const errorMessage = (error: unknown) =>
    error instanceof ApiError ? error.message : '暂时无法连接，请稍后重试。';
const fieldClass = 'mt-1 block w-full';

export function TaskComposer({ account }: { account: string }) {
    const [name, setName] = useState('');
    const navigate = useNavigate();
    const client = useQueryClient();
    const mutation = useMutation({
        mutationFn: () => createTask(account, name, { kind: 'blank' }),
        async onSuccess(task) {
            await client.invalidateQueries({
                queryKey: taskListQuery(account).queryKey,
            });
            await navigate(taskUrl(task.id));
        },
    });
    return (
        <main className="workspace-home mx-auto max-w-3xl space-y-6 px-5">
            <header className="space-y-2">
                <h1 className="text-3xl font-semibold tracking-tight">
                    今天想完成什么？
                </h1>
                <p className="text-sm text-zinc-600">
                    创建任务后，可以交代要求、查看进展和审阅结果。
                </p>
            </header>
            <form
                className="workspace-surface space-y-4 p-5"
                onSubmit={(event) => {
                    event.preventDefault();
                    if (name.trim() && !mutation.isPending) mutation.mutate();
                }}
            >
                <label>
                    任务名称
                    <input
                        className={fieldClass}
                        required
                        maxLength={120}
                        value={name}
                        onChange={(event) => setName(event.target.value)}
                    />
                </label>
                <Button primary disabled={!name.trim() || mutation.isPending}>
                    创建空白任务
                </Button>
                {mutation.error && (
                    <Notice message={errorMessage(mutation.error)} />
                )}
            </form>
        </main>
    );
}
