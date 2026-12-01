<?php

namespace App\Search;

final class IndexContext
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
        return $this->indexStrategy === null ? 'idle' : 'ready';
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
