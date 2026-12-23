<?php

namespace App\Providers;

use Illuminate\Contracts\Routing\ResponseFactory;
use Illuminate\Http\Resources\Json\JsonResource;
use Illuminate\Http\Resources\Json\ResourceCollection;
use Illuminate\Pagination\LengthAwarePaginator;
use InvalidArgumentException;

class TableResponseProvider
{
    public function boot(ResponseFactory $factory): void
    {
        $factory->macro('tableFrontend', function ($data, array $rowHeaders, int $status) {
            $paginator = match (true) {
                $data instanceof ResourceCollection => $data->resource->toArray(),
                $data instanceof JsonResource => $data->toArray(request()),
                $data instanceof LengthAwarePaginator => $data->toArray(),
                default => throw new InvalidArgumentException('A table needs a resource or a paginator'),
            };

            return $this->json(['rows' => $paginator, 'headers' => $rowHeaders], $status);
        });

        $factory->macro('tableLoose', function ($data, int $status) {
            $rows = $data instanceof JsonResource ? $data->toArray(request()) : [];

            return $this->json(['rows' => $rows], $status);
        });

        $factory->macro('tableUnwrapped', function ($data, int $status) {
            $data = $data->resource;
            $rows = $data instanceof JsonResource ? $data->toArray(request()) : [];

            return $this->json(['rows' => $rows], $status);
        });
    }
}
