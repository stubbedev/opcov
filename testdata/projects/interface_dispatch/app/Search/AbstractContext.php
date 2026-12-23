<?php

namespace App\Search;

abstract class AbstractContext
{
    private ?IndexStrategyInterface $indexStrategy = null;

    public function setStrategy(IndexStrategyInterface $strategy): void
    {
        $this->indexStrategy = $strategy;
    }

    public function useStrategy(IndexStrategyInterface $strategy): static
    {
        $this->setStrategy($strategy);
        return $this;
    }

    public function getStrategy(): ?IndexStrategyInterface
    {
        return $this->indexStrategy;
    }

    public function describe(): string
    {
        $state = fn (): string => $this->indexStrategy === null ? 'idle' : 'ready';

        return $state();
    }

    public function swap(IndexStrategyInterface $other, bool $when): void
    {
        if ($when) {
            $this->indexStrategy = $other;
        }
    }

    public function addDocument(array $item): array
    {
        return $this->indexStrategy->buildDocument($item);
    }
}
