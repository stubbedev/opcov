<?php
require __DIR__ . '/../../report/fixtures/report.inc';

function opcov_test(string $name, callable $run): void
{
    \opcov\start();
    try {
        $run();
    } finally {
        \opcov\stop($name);
    }
}

function opcov_written(): array
{
    $dir = opcov_report_dir();
    \opcov\write_report("$dir/report.json", ['absolute_paths' => true]);
    $report = json_decode(file_get_contents("$dir/report.json"), true);
    opcov_remove_dir($dir);
    return $report;
}

function opcov_functions(string $file): array
{
    return opcov_written()['files'][$file]['functions'];
}

function opcov_paths(string $file, string $function): void
{
    $report = opcov_written();
    $found = $report['files'][$file]['functions'][$function];
    $kinds = array_map(
        fn(string|array $kind): string => is_array($kind) ? key($kind) . current($kind) : $kind,
        array_column($found['outcomes'], 'kind', 'id'),
    );
    echo $function, "\n";
    foreach ($found['paths']['taken'] as $path) {
        $steps = array_map(fn(string $id): string => $kinds[$id], $path['outcomes']);
        $subjects = array_map(
            fn(int $test): string => is_array($report['tests'][$test]) ? '(' . $report['tests'][$test]['bucket'] . ')' : $report['tests'][$test],
            $path['hits'],
        );
        echo '  ', $path['entry'], ': ', implode(' ', $steps) ?: 'straight', ' <- ', implode(', ', $subjects), "\n";
    }
    echo '  gaps: ', implode(', ', $found['paths']['gaps']) ?: 'none', "\n";
}
