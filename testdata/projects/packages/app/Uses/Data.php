<?php

namespace App\Uses;

use App\Data\UserData;
use App\Models\User;
use Spatie\LaravelData\Lazy;

class Data
{
    public function fromModel(User $user): void
    {
        UserData::from($user);
    }

    public function fromArray(): void
    {
        UserData::from(['name' => 'Ann', 'title' => 'Dr']);
    }

    public function fromName(): void
    {
        UserData::from('Ann');
    }

    public function validated(): void
    {
        UserData::validateAndCreate(['name' => 'Ann', 'title' => 'Dr']);
    }

    public function unknown($payload): void
    {
        UserData::from($payload);
    }

    public function validateOnly(): void
    {
        UserData::validate(['name' => 'Ann']);
    }

    /**
     * @param list<User> $users
     */
    public function collected(array $users): void
    {
        UserData::collect($users);
    }

    public function transformed(UserData $data): void
    {
        $data->toArray();
    }

    public function responded(UserData $data, $request): void
    {
        $data->toResponse($request);
    }

    public function encoded(UserData $data): string
    {
        return json_encode($data);
    }

    public function factory(): void
    {
        UserData::factory()->from(['name' => 'Ann']);
    }

    public function spread(array $payloads): void
    {
        UserData::from(...$payloads);
    }

    public function lazy(): Lazy
    {
        return Lazy::create($this->expensive(...));
    }

    public function expensive(): string
    {
        return 'value';
    }

    public function mailed(): callable
    {
        return function ($message): void {
            $message->from('noreply@example.com');
        };
    }
}
