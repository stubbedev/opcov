<?php

namespace Acme\Kit;

/**
 * @template TEntity
 */
class Repo
{
    /**
     * @var array<int, TEntity>
     */
    protected array $entities = [];

    /**
     * @param TEntity $entity
     */
    public function add(int $id, mixed $entity): void
    {
        $this->entities[$id] = $entity;
    }

    /**
     * @return TEntity
     */
    public function find(int $id): mixed
    {
        return $this->entities[$id];
    }
}
