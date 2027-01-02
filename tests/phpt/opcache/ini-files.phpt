--TEST--
A PHP that reads its settings from the files of a scanned directory collects when one loads and enables opcov, has no opcov when none does, and lists every OPcache conflict of those files with its problem and fix in get_status()
--SKIPIF--
<?php
require __DIR__ . '/../support/coverage.inc';
if (opcov_opcache_ini() === null) {
    die('skip OPcache is neither built in nor named by OPCOV_OPCACHE_EXTENSION');
}
?>
--FILE--
<?php
require __DIR__ . '/../support/coverage.inc';
$extension = current(array_filter(opcov_extra_args(), static fn (string $argument): bool => str_starts_with($argument, 'extension=') && str_contains($argument, 'opcov'))) ?: throw new RuntimeException('TEST_PHP_EXTRA_ARGS loads no opcov extension');
$support = __DIR__ . '/../support/coverage.inc';
$fixtures = __DIR__ . '/fixtures';
$scanned = sys_get_temp_dir() . '/opcov-ini-files-' . getmypid();
mkdir($scanned);
$script = "$scanned/script.php";
file_put_contents($script, <<<PHP
<?php
if (!extension_loaded('opcov')) {
    exit("opcov is not loaded\n");
}
require '$support';
echo opcov_refusal();
\$status = \opcov\get_status();
echo json_encode(['off_code' => \$status['off_code'], 'conflicts' => \$status['conflicts']], JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES), "\n";
if (\$status['off_code'] === null) {
    require '$fixtures/branch.php';
    echo opcov_lines('$fixtures/branch.php', static fn () => pick(1));
    echo opcov_branches('$fixtures/branch.php', static fn () => pick(1));
}
PHP);
$php = static function (string $ini) use ($scanned, $script): string {
    file_put_contents("$scanned/opcov.ini", $ini);
    $child = opcov_spawn([PHP_BINARY, $script], ['PHP_INI_SCAN_DIR' => $scanned, 'PHPRC' => '']);
    return "exit $child->status\n$child->output";
};
$enabled = "$extension\nopcov.enabled=1\nopcov.collect_paths=$fixtures\n";
$opcache = '';
foreach (opcov_opcache_ini() as $name => $value) {
    $opcache .= "$name=$value\n";
}
echo $php($enabled);
echo $php('');
echo $php("$enabled{$opcache}opcache.enable_cli=1\nopcache.protect_memory=1\n");
unlink($script);
unlink("$scanned/opcov.ini");
rmdir($scanned);
?>
--EXPECT--
exit 0
can collect
{
    "off_code": null,
    "conflicts": []
}
branch.php
  covered: 4,5
  uncovered: 7,8
  pick: IfTrue@4
exit 0
opcov is not loaded
exit 0
opcov cannot collect coverage: opcache.protect_memory=1 makes the compiled code read-only, so probes cannot be installed; set opcache.protect_memory=0 [opcache-protect-memory]; opcache.optimization_level=0x7FFEBFFF lets the OPcache optimizer remove and merge code, so lines and outcomes disappear from the report; set opcache.optimization_level=0 [opcache-optimizer]
{
    "off_code": "opcache-protect-memory",
    "conflicts": [
        {
            "code": "opcache-protect-memory",
            "fix": "set opcache.protect_memory=0",
            "problem": "opcache.protect_memory=1 makes the compiled code read-only, so probes cannot be installed"
        },
        {
            "code": "opcache-optimizer",
            "fix": "set opcache.optimization_level=0",
            "problem": "opcache.optimization_level=0x7FFEBFFF lets the OPcache optimizer remove and merge code, so lines and outcomes disappear from the report"
        }
    ]
}