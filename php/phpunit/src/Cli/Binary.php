<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Cli;

use OpCov\PHPUnit\AtomicFile;
use OpCov\PHPUnit\Handshake;
use RuntimeException;

final readonly class Binary
{
    private const string RELEASES = 'https://github.com/stubbedev/opcov/releases/download';

    public function __construct(
        private string $releaseUrl,
        private string $version,
        private Platform $platform,
        private string $cacheDirectory,
    ) {}

    public static function forPackage(): self
    {
        return new self(
            self::RELEASES . '/v' . Handshake::PACKAGE_VERSION,
            Handshake::PACKAGE_VERSION,
            Platform::host(),
            Cache::root() . '/opcov/' . Handshake::PACKAGE_VERSION,
        );
    }

    public function asset(): string
    {
        return sprintf('opcov-cli-v%s-%s', $this->version, $this->platform->name);
    }

    public function ensure(): string
    {
        $cached = $this->cacheDirectory . '/' . $this->asset();

        if (!is_file($cached)) {
            $this->fetch($cached);
        }

        return $cached;
    }

    private function fetch(string $cached): void
    {
        Cache::directory($this->cacheDirectory);
        $asset = $this->asset();
        $sums = Download::toString(
            $this->releaseUrl . '/SHA256SUMS',
            $this->cacheDirectory . '/.SHA256SUMS.' . bin2hex(random_bytes(8)),
        );
        $expected = Cache::checksum($sums, $asset);

        if ($expected === null) {
            throw new RuntimeException(sprintf('%s/SHA256SUMS does not list %s', $this->releaseUrl, $asset));
        }

        AtomicFile::replace($cached, function (string $temporary) use ($asset, $expected): void {
            Download::toFile($this->releaseUrl . '/' . $asset, $temporary);
            $actual = hash_file('sha256', $temporary);

            if ($actual === false || !hash_equals($expected, $actual)) {
                throw new RuntimeException(sprintf(
                    '%s/%s has sha256 %s, but SHA256SUMS lists %s',
                    $this->releaseUrl,
                    $asset,
                    $actual === false ? 'unknown' : $actual,
                    $expected,
                ));
            }

            Cache::executable($temporary);
        });
    }
}
