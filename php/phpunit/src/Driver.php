<?php

declare(strict_types=1);

namespace OpCov\PHPUnit;

use LogicException;
use OpCov\PHPUnit\Branch\FileBranches;
use SebastianBergmann\CodeCoverage\Data\RawCodeCoverageData;
use SebastianBergmann\CodeCoverage\Driver\Driver as CodeCoverageDriver;
use SebastianBergmann\CodeCoverage\Driver\Granularity;

final class Driver extends CodeCoverageDriver
{
    private readonly Version $version;

    private readonly bool $collects;

    /**
     * @var array<string, true>
     */
    private array $described = [];

    /**
     * @var array<string, FileBranches>
     */
    private array $models = [];

    public function __construct(?Version $recordedBy = null)
    {
        $this->collects = $recordedBy === null;
        $this->version = $recordedBy ?? Handshake::verifyLoadedExtension();
    }

    // @mago-expect analysis:missing-override-attribute
    public function name(): string
    {
        return 'opcov';
    }

    // @mago-expect analysis:missing-override-attribute
    public function version(): string
    {
        return $this->version->toString();
    }

    #[\Override]
    public function nameAndVersion(): string
    {
        return $this->name() . ' ' . $this->version();
    }

    // @mago-expect analysis:missing-override-attribute
    protected function canCollectBranchCoverage(): bool
    {
        return true;
    }

    #[\Override]
    public function start(): void
    {
        if (!$this->collects) {
            throw new LogicException(sprintf(
                'this driver replays a report recorded by opcov %s and cannot collect',
                $this->version->toString(),
            ));
        }

        \opcov\start();
    }

    #[\Override]
    public function stop(): RawCodeCoverageData
    {
        $hits = \opcov\stop();
        \opcov\reset();
        $raw = new RawCoverage();
        $branches = $this->granularity() !== Granularity::Line;
        $undescribed = array_keys(array_diff_key($hits, $branches ? $this->models : $this->described));

        foreach ($undescribed === [] ? [] : \opcov\executable($undescribed) as $file => $model) {
            $this->described[$file] = true;
            $raw->unexecutedLines($file, array_keys($model['lines']));

            if ($branches) {
                $this->models[$file] = FileBranches::fromModel($model['functions'], $file, $file, 0);
                $raw->functions($file, $this->models[$file]->unexecuted());
            }
        }

        foreach ($hits as $file => $hit) {
            $raw->executedLines($file, array_keys($hit['lines']));

            if ($branches) {
                $model = $this->modelOf($file);
                $raw->functions($file, $model->coverage($model->taken($hit['functions'])));
            }
        }

        return $raw->build();
    }

    private function modelOf(string $file): FileBranches
    {
        return (
            $this->models[$file] ?? throw new LogicException(sprintf(
                'opcov\\executable() did not describe %s, whose hits opcov\\stop() returned',
                $file,
            ))
        );
    }
}
