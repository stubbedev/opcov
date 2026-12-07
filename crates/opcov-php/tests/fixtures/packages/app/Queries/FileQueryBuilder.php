<?php

namespace App\Queries;

use App\Data\AddressData;
use Illuminate\Database\Eloquent\Builder;

class FileQueryBuilder extends Builder
{
    private AddressData $address;

    public function hasThumbnail(string $type): self
    {
        return $this->whereExists(function ($query) use ($type): void {
            $query->selectRaw('1')->from('file_thumbnails')->whereColumn('file_thumbnails.type', $type);
        });
    }

    public function hasOwner(): self
    {
        return $this->whereIn('owner_id', function ($sub): void {
            $sub->from('owners');
        });
    }

    public function addressed(): void
    {
        $this->address->from('addresses');
    }
}
