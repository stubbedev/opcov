<?php
$result = [
    'loaded' => extension_loaded('opcov'),
    'php' => PHP_VERSION,
    'zts' => ZEND_THREAD_SAFE,
    'sapi' => PHP_SAPI,
    'ini_file' => php_ini_loaded_file() ?: null,
    'scanned_files' => php_ini_scanned_files() ?: null,
];
if ($result['loaded']) {
    $result['version'] = \opcov\version();
    try {
        \opcov\ensure_can_collect();
        \opcov\start();
        require __DIR__ . '/probe.php';
        opcov_doctor_probe(true);
        $hits = \opcov\stop();
        \opcov\reset();
        $file = __DIR__ . '/probe.php';
        $function = $hits[$file]['functions']['opcov_doctor_probe'] ?? [];
        $result['probe'] = [
            'covered' => array_keys($hits[$file]['lines'] ?? []),
            'executable' => array_keys(\opcov\executable([$file])[$file]['lines'] ?? []),
            'outcomes' => count($function['outcomes'] ?? []),
        ];
    } catch (\Throwable $e) {
        $result['refusal'] = get_class($e) . ': ' . $e->getMessage();
    }
    $result['status'] = \opcov\get_status();
}
file_put_contents($argv[1], json_encode($result, JSON_THROW_ON_ERROR));
