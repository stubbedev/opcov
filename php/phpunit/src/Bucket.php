<?php

declare(strict_types=1);

namespace OpCov\PHPUnit;

use InvalidArgumentException;
use Throwable;

final readonly class Bucket
{
    /**
     * @param 'bootstrap'|'providers'|'class_setup'|'between_tests' $kind
     * @param ?non-empty-string $class
     */
    private function __construct(
        public string $kind,
        public ?string $class,
    ) {}

    public static function bootstrap(): self
    {
        return new self('bootstrap', null);
    }

    /**
     * @param non-empty-string $class
     */
    public static function providers(string $class): self
    {
        return new self('providers', $class);
    }

    /**
     * @param non-empty-string $class
     */
    public static function classSetup(string $class): self
    {
        return new self('class_setup', $class);
    }

    public function attributeWhatRan(): void
    {
        try {
            \opcov\attribute_outside($this->kind, $this->class);
        } catch (Throwable $cause) {
            Abort::because(sprintf('attributing what ran in the %s', $this->label()), $cause);
        }
    }

    /**
     * @param array<array-key, mixed> $entry
     */
    public static function fromJson(array $entry, string $what): self
    {
        $class = array_key_exists('class', $entry) ? Json::nonEmptyString($entry['class'], $what . '.class') : null;
        $unknown = array_diff(array_keys($entry), ['bucket', 'class']);

        if ($unknown !== []) {
            throw new InvalidArgumentException(sprintf(
                '%s has the unknown member %s',
                $what,
                (string) reset($unknown),
            ));
        }

        $kind = Json::string($entry['bucket'] ?? null, $what . '.bucket');

        if ($class === null && $kind === 'bootstrap') {
            return self::bootstrap();
        }

        if ($class === null && $kind === 'between_tests') {
            return new self('between_tests', null);
        }

        if ($class !== null && $kind === 'providers') {
            return self::providers($class);
        }

        if ($class !== null && $kind === 'class_setup') {
            return self::classSetup($class);
        }

        throw new InvalidArgumentException(sprintf(
            '%s is not a bucket: bootstrap or between_tests without a class, or providers or class_setup with one',
            $what,
        ));
    }

    /**
     * @return non-empty-string
     */
    public function label(): string
    {
        return match ($this->kind) {
            'bootstrap' => 'bootstrap',
            'providers' => sprintf('data providers of %s', $this->class ?? ''),
            'class_setup' => sprintf('class setup of %s', $this->class ?? ''),
            'between_tests' => 'between tests',
        };
    }
}
